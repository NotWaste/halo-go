package theme

import (
	"html/template"
	"time"
)

type User struct {
	Nickname    string
	Avatar      string
	Description string
}

type Menu struct {
	Name   string
	URL    string
	Target string
}

// Settings are anatole's theme settings, typed and merged with settings.yaml defaults.
type Settings struct {
	PostTitleUpper bool
	BlogTitleUpper bool
	AvatarCircle   bool
	Hitokoto       bool
	RSS            bool
	Icon           string
	GoogleColor    string
	Scrollbar      template.CSS
	CodePretty     string
	Custom         template.CSS
	Social         []Social
}

type Social struct {
	Icon string
	URL  template.URL
}

type Site struct {
	Title          string
	URL            string
	Logo           string
	Favicon        string
	ThemeBase      string
	AtomURL        string
	SEOKeywords    string
	SEODescription string
	SpiderDisabled bool
	CustomHead     template.HTML
	ContentHead    template.HTML
	Statistics     template.HTML
	FooterInfo     template.HTML
	User           User
	Settings       Settings
	Menus          []Menu
}

type Term struct {
	Name     string
	FullPath string
}

type Post struct {
	Title      string
	FullPath   string
	ShareURL   string // absolute URL for share links
	CreateTime time.Time
	Summary    string
	Content    template.HTML
	Tags       []Term
}

type Page struct {
	*Site
	Title           string
	MetaKeywords    string
	MetaDescription string
	IsPost          bool // post or sheet: enables code highlighting and content head
	IsSearch        bool
	Posts           []Post
	Archives        []ArchiveYear
	Links           []Link
	Post            *Post
	PrevPost        *Post
	NextPost        *Post
	PrevPage        string
	NextPage        string
}

type ArchiveYear struct {
	Year  int
	Posts []Post
}

type Link struct {
	Name        string
	URL         string
	Description string
}

type PhotosPage struct {
	*Site
	Photos []Photo
}

type Photo struct {
	Name        string
	URL         string
	Thumbnail   string
	Description string
	TakeTime    string
}

type SitemapEntry struct {
	Title string
	URL   string
	Date  time.Time
}

type SitemapPage struct {
	*Site
	Birthday   time.Time
	Posts      []SitemapEntry
	Categories []SitemapEntry
	Tags       []SitemapEntry
}

type PasswordPage struct {
	*Site
	EncryptType string
	Slug        string
	Error       string
}
