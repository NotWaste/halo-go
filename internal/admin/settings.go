package admin

import (
	"embed"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

//go:embed data
var data embed.FS

const themeID = "caicai_anatole"

type themeItem struct {
	Name         string `json:"name"`
	DataType     string `json:"dataType"`
	DefaultValue any    `json:"defaultValue"`
}

type themeGroup struct {
	Name  string      `json:"name"`
	Items []themeItem `json:"items"`
}

var (
	themeProperty   map[string]any
	themeConfigRaw  json.RawMessage
	themeConfigData []themeGroup
)

func init() {
	b, _ := data.ReadFile("data/theme.json")
	if err := json.Unmarshal(b, &themeProperty); err != nil {
		panic(err)
	}
	themeConfigRaw, _ = data.ReadFile("data/theme-configurations.json")
	if err := json.Unmarshal(themeConfigRaw, &themeConfigData); err != nil {
		panic(err)
	}
}

// typedOption converts a stored option string to the JSON type legacy PropertyEnum would produce.
func typedOption(key, raw string) any {
	def, known := optionDefs[key]
	if !known {
		return raw
	}
	switch def.kind {
	case kindBool:
		return strings.EqualFold(strings.TrimSpace(raw), "true")
	case kindInt:
		if n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil {
			return n
		}
		return raw // legacy returns the raw string when conversion fails (e.g. rss_content_type)
	}
	return raw
}

func (a *API) optionMap(c *gin.Context) (map[string]any, error) {
	stored, err := a.st.Options(c.Request.Context())
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(stored)+len(optionDefs))
	for k, d := range optionDefs {
		if unlistedDefault(k) {
			continue
		}
		if d.def != "" || d.kind != kindString {
			out[k] = typedOption(k, d.def)
		}
	}
	for k, v := range stored {
		out[k] = typedOption(k, v)
	}
	return out, nil
}

// unlistedDefault reports option groups whose defaults legacy never merged into map_view.
func unlistedDefault(key string) bool {
	for _, p := range []string{"bos_baidu_", "cos_tencent_", "obs_huawei_", "minio_"} {
		if strings.HasPrefix(key, p) {
			return true
		}
	}
	return false
}

func (a *API) optionsMapView(c *gin.Context) (any, error) { return a.optionMap(c) }

func (a *API) optionsByKeys(c *gin.Context) (any, error) {
	var keys []string
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	if err := c.ShouldBindJSON(&keys); err != nil {
		return nil, badRequest("参数错误")
	}
	all, err := a.optionMap(c)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, k := range keys {
		if v, ok := all[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func theme(activated bool) map[string]any {
	out := make(map[string]any, len(themeProperty))
	for k, v := range themeProperty {
		out[k] = v
	}
	out["activated"] = activated
	return out
}

func (a *API) themes(c *gin.Context) (any, error)      { return []any{theme(true)}, nil }
func (a *API) activeTheme(c *gin.Context) (any, error) { return theme(true), nil }

func (a *API) themeByID(c *gin.Context) (any, error) {
	if c.Param("theme") != themeID {
		return nil, notFound("主题不存在")
	}
	return theme(true), nil
}

func (a *API) themeConfigurations(c *gin.Context) (any, error) {
	if t := c.Param("theme"); t != "" && t != themeID {
		return nil, notFound("主题不存在")
	}
	return themeConfigRaw, nil
}

// themeSettings returns stored values typed by settings.yaml, falling back to non-null defaults.
func (a *API) themeSettings(c *gin.Context) (any, error) {
	if t := c.Param("theme"); t != "" && t != themeID {
		return nil, notFound("主题不存在")
	}
	stored, err := a.st.ThemeSettings(c.Request.Context(), themeID)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, g := range themeConfigData {
		for _, it := range g.Items {
			raw, ok := stored[it.Name]
			switch {
			case ok && it.DataType == "BOOL":
				out[it.Name] = strings.EqualFold(raw, "true")
			case ok && (it.DataType == "LONG" || it.DataType == "INTEGER"):
				n, _ := strconv.ParseInt(raw, 10, 64)
				out[it.Name] = n
			case ok:
				out[it.Name] = raw
			case it.DefaultValue != nil:
				out[it.Name] = it.DefaultValue
			}
		}
	}
	return out, nil
}

func (a *API) noCustomTemplates(c *gin.Context) (any, error) { return []string{}, nil }

func (a *API) emptyPage(c *gin.Context) (any, error) { return emptyPage(c), nil }
func (a *API) emptyList(c *gin.Context) (any, error) { return []any{}, nil }
