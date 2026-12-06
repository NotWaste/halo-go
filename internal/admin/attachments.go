package admin

import (
	"database/sql"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/NotWaste/halo-go/internal/store"
)

const (
	maxUpload       = 100 << 20 // per file
	maxThumbPixels  = 16e6      // skip decoding bigger images to protect a 2 GB box
	thumbBox        = 256
	thumbnailSuffix = "-thumbnail"
)

// splitName mirrors legacy FilenameUtils.getBasename/getExtension, including .tar.gz style extensions.
func splitName(filename string) (base, ext string) {
	if i := strings.LastIndexAny(filename, `/\`); i >= 0 {
		filename = filename[i+1:]
	}
	parts := strings.Split(filename, ".")
	if n := len(parts); n >= 3 && (parts[n-1] == "gz" || parts[n-1] == "bz2") {
		return strings.Join(parts[:n-2], "."), parts[n-2] + "." + parts[n-1]
	}
	dot := strings.LastIndex(filename, ".")
	if dot < 0 {
		return filename, ""
	}
	return filename[:dot], filename[dot+1:]
}

func joinName(base, ext string) string {
	if strings.TrimSpace(ext) != "" {
		return base + "." + ext
	}
	return base
}

func (a *API) uploadOne(c *gin.Context, fh *multipart.FileHeader) (*store.Attachment, error) {
	if fh.Size > maxUpload {
		return nil, &apiError{http.StatusRequestEntityTooLarge, "附件过大"}
	}
	base, ext := splitName(fh.Filename)
	if strings.TrimSpace(base) == "" || base == "." || base == ".." {
		return nil, badRequest("文件名无效")
	}
	now := time.Now()
	sub := path.Join("upload", now.Format("2006"), now.Format("01"))
	key := path.Join(sub, joinName(base, ext))
	exists, err := a.st.LocalKeyExists(c.Request.Context(), key)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(a.workDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := root.MkdirAll(sub, 0o755); err != nil {
		return nil, err
	}
	dst, err := createExclusive(root, sub, &base, ext, exists)
	if err != nil {
		return nil, err
	}
	key = path.Join(sub, joinName(base, ext))
	src, err := fh.Open()
	if err != nil {
		dst.Close()
		root.Remove(key)
		return nil, err
	}
	size, err := io.Copy(dst, src)
	src.Close()
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		root.Remove(key)
		return nil, err
	}

	mediaType := fh.Header.Get("Content-Type")
	if mediaType == "" {
		mediaType = "application/octet-stream"
	}
	att := &store.Attachment{
		Name: base, Path: key, FileKey: sql.NullString{String: key, Valid: true},
		ThumbPath: sql.NullString{String: key, Valid: true}, MediaType: mediaType,
		Suffix: sql.NullString{String: ext, Valid: true}, Size: size,
		Width: sql.NullInt32{Valid: true}, Height: sql.NullInt32{Valid: true}, Type: sql.NullInt32{Valid: true},
	}
	if strings.HasPrefix(mediaType, "image/") {
		a.imageMeta(root, sub, base, ext, key, att)
	}
	if err := a.st.CreateAttachment(c.Request.Context(), att); err != nil {
		root.Remove(key)
		if att.ThumbPath.String != key {
			root.Remove(att.ThumbPath.String)
		}
		return nil, err
	}
	return att, nil
}

// createExclusive creates the upload file without overwriting; a taken name gets "-<millis>" like legacy.
func createExclusive(root *os.Root, sub string, base *string, ext string, rename bool) (*os.File, error) {
	for i := 0; i < 5; i++ {
		name := *base
		if rename || i > 0 {
			name = *base + "-" + strconv.FormatInt(time.Now().UnixMilli(), 10)
		}
		f, err := root.OpenFile(path.Join(sub, joinName(name, ext)), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			*base = name
			return f, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		time.Sleep(time.Millisecond)
	}
	return nil, errors.New("could not allocate a unique file name")
}

// decodeSlot serializes image decoding; a decoded 16 MP image needs ~64 MB.
var decodeSlot = make(chan struct{}, 1)

// imageMeta fills width/height and writes a 256x256-bounded thumbnail; on failure the thumbnail is the original.
func (a *API) imageMeta(root *os.Root, sub, base, ext, key string, att *store.Attachment) {
	f, err := root.Open(key)
	if err != nil {
		return
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > math.MaxInt32 || cfg.Height > math.MaxInt32 {
		return
	}
	att.Width = sql.NullInt32{Int32: int32(cfg.Width), Valid: true}
	att.Height = sql.NullInt32{Int32: int32(cfg.Height), Valid: true}
	if float64(cfg.Width)*float64(cfg.Height) > maxThumbPixels {
		return
	}
	enc := encoder(strings.ToLower(ext))
	if enc == nil {
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return
	}
	decodeSlot <- struct{}{}
	defer func() { <-decodeSlot }()
	src, _, err := image.Decode(f)
	if err != nil {
		return
	}
	scale := min(float64(thumbBox)/float64(cfg.Width), float64(thumbBox)/float64(cfg.Height))
	w, h := max(int(float64(cfg.Width)*scale+0.5), 1), max(int(float64(cfg.Height)*scale+0.5), 1)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	thumbKey := path.Join(sub, joinName(base+thumbnailSuffix, ext))
	// never overwrite an existing file (it may be another attachment); legacy also gives up then
	out, err := root.OpenFile(thumbKey, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return
	}
	err = enc(out, dst)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		root.Remove(thumbKey)
		return
	}
	att.ThumbPath = sql.NullString{String: thumbKey, Valid: true}
}

func encoder(ext string) func(io.Writer, image.Image) error {
	switch ext {
	case "jpg", "jpeg":
		return func(w io.Writer, m image.Image) error { return jpeg.Encode(w, m, &jpeg.Options{Quality: 85}) }
	case "png":
		return png.Encode
	case "gif":
		return func(w io.Writer, m image.Image) error { return gif.Encode(w, m, nil) }
	}
	return nil
}

// cleanupMultipart removes spilled multipart temp files once the request is done.
func cleanupMultipart(c *gin.Context) {
	if f := c.Request.MultipartForm; f != nil {
		f.RemoveAll()
	}
}

func (a *API) upload(c *gin.Context) (any, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUpload+1<<20)
	defer cleanupMultipart(c)
	fh, err := c.FormFile("file")
	if err != nil {
		return nil, badRequest("请选择要上传的文件")
	}
	att, err := a.uploadOne(c, fh)
	if err != nil {
		return nil, err
	}
	return a.attachment(att), nil
}

func (a *API) uploads(c *gin.Context) (any, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 10*maxUpload)
	defer cleanupMultipart(c)
	form, err := c.MultipartForm()
	if err != nil || len(form.File["files"]) == 0 {
		return nil, badRequest("请选择要上传的文件")
	}
	out := []attachmentDTO{}
	for _, fh := range form.File["files"] {
		att, err := a.uploadOne(c, fh)
		if err != nil {
			return nil, err
		}
		out = append(out, a.attachment(att))
	}
	return out, nil
}

func (a *API) renameAttachment(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	var p struct {
		Name string `json:"name"`
	}
	if err := bind(c, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Name) == "" || runes(p.Name) > 255 {
		return nil, badRequest("附件名称不能为空")
	}
	if err := a.st.RenameAttachment(c.Request.Context(), id, p.Name); err != nil {
		return nil, err
	}
	return a.getAttachment(c)
}

// removeAttachment deletes the row, then the local file and its derived thumbnail.
func (a *API) removeAttachment(c *gin.Context, id int32) (*store.Attachment, error) {
	att, err := a.st.AttachmentByID(c.Request.Context(), id)
	if err != nil {
		return nil, err
	}
	if att.Type.Int32 != 0 {
		return nil, badRequest("halo-go 只能删除本地附件")
	}
	if err := a.st.DeleteAttachment(c.Request.Context(), id); err != nil {
		return nil, err
	}
	// Only files under upload/ that no other attachment references are removed.
	keys := []string{att.FileKey.String}
	if t := att.ThumbPath.String; t != att.FileKey.String {
		keys = append(keys, t)
	}
	for _, key := range keys {
		if key == "" || !strings.HasPrefix(key, "upload/") || !filepath.IsLocal(key) {
			continue
		}
		if used, err := a.st.LocalKeyExists(c.Request.Context(), key); err != nil || used {
			continue
		}
		if root, err := os.OpenRoot(a.workDir); err == nil {
			root.Remove(key)
			root.Close()
		}
	}
	return att, nil
}

func (a *API) deleteAttachment(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	att, err := a.removeAttachment(c, id)
	if err != nil {
		return nil, err
	}
	return a.attachment(att), nil
}

func (a *API) deleteAttachments(c *gin.Context) (any, error) {
	var ids []int32
	if err := bind(c, &ids); err != nil {
		return nil, err
	}
	out := []attachmentDTO{}
	for _, id := range ids {
		att, err := a.removeAttachment(c, id)
		if err != nil {
			return nil, err
		}
		out = append(out, a.attachment(att))
	}
	return out, nil
}
