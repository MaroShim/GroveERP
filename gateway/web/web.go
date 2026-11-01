package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
)

//go:embed templates/* static/*
var webFS embed.FS

// LoadTemplates parses all embedded HTML templates.
func LoadTemplates() (*template.Template, error) {
	tmpl, err := template.ParseFS(webFS, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("failed to parse embedded templates: %w", err)
	}
	return tmpl, nil
}

// GetStaticAsset returns the bytes of a static asset from embedded webFS.
func GetStaticAsset(name string) ([]byte, error) {
	return webFS.ReadFile("static/" + name)
}

// Render executes the named template safely into a buffer before writing to the Hertz response.
func Render(c *app.RequestContext, tmpl *template.Template, name string, data any) error {
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		return fmt.Errorf("template render error (%s): %w", name, err)
	}

	c.SetContentType("text/html; charset=utf-8")
	c.SetStatusCode(http.StatusOK)
	c.Response.SetBody(buf.Bytes())
	return nil
}
