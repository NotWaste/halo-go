package theme

import (
	"bytes"
	"html/template"
	"io"
	"sync"
	"time"

	"github.com/NotWaste/halo-go/web"
)

const ThemeBase = "/themes/caicai_anatole"

const maxPooledBuf = 256 << 10

type Renderer struct {
	tpl  *template.Template
	bufs sync.Pool
}

func Load() (*Renderer, error) {
	funcs := template.FuncMap{
		"date": func(t time.Time) string { return t.Format("2006-01-02") },
		"sitemapRow": func(e SitemapEntry, blog string) any {
			return struct {
				Entry SitemapEntry
				Blog  string
			}{e, blog}
		},
	}
	tpl, err := template.New("anatole").Funcs(funcs).ParseFS(web.Themes, "themes/anatole/templates/*.gohtml")
	if err != nil {
		return nil, err
	}
	return &Renderer{tpl: tpl, bufs: sync.Pool{New: func() any { return new(bytes.Buffer) }}}, nil
}

// Render executes into a pooled buffer first so a template error never leaks a partial page.
func (r *Renderer) Render(w io.Writer, name string, data any) error {
	buf := r.bufs.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		if buf.Cap() <= maxPooledBuf {
			r.bufs.Put(buf)
		}
	}()
	if err := r.tpl.ExecuteTemplate(buf, name, data); err != nil {
		return err
	}
	_, err := buf.WriteTo(w)
	return err
}
