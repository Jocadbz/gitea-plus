package contrib

import (
	"bytes"
	"html/template"
	"os"
	"strings"
	"testing"
)

type locale struct{}

func (locale) Tr(args ...any) string { return "translated" }

type contextValue struct{ Locale locale }

func TestHomeTemplateFallback(t *testing.T) {
	source, err := os.ReadFile("home.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := template.New("home").Funcs(template.FuncMap{
		"ctx":            func() contextValue { return contextValue{} },
		"svg":            func(string) string { return "" },
		"AssetUrlPrefix": func() string { return "/assets" },
		"AppName":        func() string { return "Gitea" },
	})
	tmpl, err = tmpl.Parse(`{{define "base/head"}}{{end}}{{define "base/footer"}}{{end}}` + string(source))
	if err != nil {
		t.Fatal(err)
	}
	var anonymous bytes.Buffer
	if err := tmpl.Execute(&anonymous, struct{ IsSigned bool }{false}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(anonymous.String(), `href="/user/login"`) || !strings.Contains(anonymous.String(), `href="/explore/repos"`) {
		t.Fatal("anonymous fallback links missing")
	}
	var signed bytes.Buffer
	if err := tmpl.Execute(&signed, struct{ IsSigned bool }{true}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(signed.String(), "data-gp-home") {
		t.Fatal("custom anonymous home rendered for signed-in user")
	}
}
