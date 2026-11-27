package frontend

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

//go:embed static/*
var files embed.FS

const marker = ".gitea-plus-managed"
const begin = "<!-- BEGIN GITEA PLUS MANAGED -->"
const end = "<!-- END GITEA PLUS MANAGED -->"
const legacyHook = begin + `
<link rel="stylesheet" href="/assets/gitea-plus/extension.css">
<script nonce="{{ctx.CspScriptNonce}}" defer src="/assets/gitea-plus/extension.js"></script>
` + end

// hookBlock versions the URLs so frontend updates are not hidden by Gitea's
// long-lived asset cache.
func hookBlock() (string, error) {
	js, err := files.ReadFile("static/extension.js")
	if err != nil {
		return "", err
	}
	css, err := files.ReadFile("static/extension.css")
	if err != nil {
		return "", err
	}
	jsSum, cssSum := sha256.Sum256(js), sha256.Sum256(css)
	return begin + "\n" +
		`<link rel="stylesheet" href="/assets/gitea-plus/extension.css?v=` + hex.EncodeToString(cssSum[:6]) + `">` + "\n" +
		`<script nonce="{{ctx.CspScriptNonce}}" defer src="/assets/gitea-plus/extension.js?v=` + hex.EncodeToString(jsSum[:6]) + `"></script>` + "\n" +
		end, nil
}

// ManagedDir creates an owned namespace or refuses an unmarked directory.
func ManagedDir(custom string) (string, error) {
	parent := filepath.Join(custom, "public", "assets")
	if err := os.MkdirAll(parent, 0755); err != nil {
		return "", err
	}
	dir := filepath.Join(parent, "gitea-plus")
	err := os.Mkdir(dir, 0755)
	if err == nil {
		if err := os.WriteFile(filepath.Join(dir, marker), []byte("Gitea Plus generated assets\n"), 0644); err != nil {
			return "", err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("managed assets path is not a real directory")
	}
	info, err = os.Lstat(filepath.Join(dir, marker))
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("assets directory exists without a Gitea Plus marker; refusing to use it")
	}
	return dir, nil
}

func AtomicWrite(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".gp-tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			tmp.Close()
			return errors.New("refusing to replace a non-regular file")
		}
		if stat, ok := info.Sys().(*syscall.Stat_t); ok {
			if err := tmp.Chown(int(stat.Uid), int(stat.Gid)); err != nil {
				tmp.Close()
				return err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode.Perm()); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// Install deploys embedded frontend files and merges the small native hook.
func Install(custom string) error {
	dir, err := ManagedDir(custom)
	if err != nil {
		return err
	}
	header := filepath.Join(custom, "templates", "custom", "header.tmpl")
	if err := os.MkdirAll(filepath.Dir(header), 0755); err != nil {
		return err
	}
	existing, err := os.ReadFile(header)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if info, statErr := os.Lstat(header); statErr == nil && !info.Mode().IsRegular() {
		return errors.New("header hook is not a regular file")
	}
	hook, err := hookBlock()
	if err != nil {
		return err
	}
	text := string(existing)
	startCount, endCount := strings.Count(text, begin), strings.Count(text, end)
	if startCount != endCount || startCount > 1 {
		return errors.New("conflicting Gitea Plus hook markers")
	}
	if startCount == 1 {
		start := strings.Index(text, begin)
		stop := strings.Index(text, end)
		if stop < start {
			return errors.New("malformed Gitea Plus hook markers")
		}
		current := text[start : stop+len(end)]
		if current != hook && current != legacyHook {
			return errors.New("existing Gitea Plus hook was modified; resolve it manually")
		}
		text = text[:start] + hook + text[stop+len(end):]
	} else {
		if len(existing) > 0 && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += hook + "\n"
	}
	for _, name := range []string{"extension.js", "extension.css"} {
		content, err := files.ReadFile("static/" + name)
		if err != nil {
			return err
		}
		if err := AtomicWrite(filepath.Join(dir, name), content, 0644); err != nil {
			return fmt.Errorf("install %s: %w", name, err)
		}
	}
	if text != string(existing) {
		mode := os.FileMode(0644)
		if info, err := os.Stat(header); err == nil {
			mode = info.Mode().Perm()
		}
		if err := AtomicWrite(header, []byte(text), mode); err != nil {
			return err
		}
	}
	return nil
}

// HookInstalled reports whether Gitea's custom header loads the assets. Gitea
// only reads this template at startup, so a stale page usually means it was
// never restarted after install.
func HookInstalled(custom string) error {
	header := filepath.Join(custom, "templates", "custom", "header.tmpl")
	body, err := os.ReadFile(header)
	if err != nil {
		return errors.New("template hook missing; run the install command")
	}
	text := string(body)
	if strings.Count(text, begin) != 1 || strings.Count(text, end) != 1 || !strings.Contains(text, "gitea-plus/extension.js") {
		return errors.New("template hook missing; run the install command")
	}
	return nil
}
