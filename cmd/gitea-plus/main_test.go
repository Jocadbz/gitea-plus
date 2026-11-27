package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupAndKeygen(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "session.key")
	if err := run([]string{"keygen", "--output", key}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(key); err != nil || len(data) != 32 {
		t.Fatalf("bad key: %v", err)
	}
	if err := run([]string{"keygen", "--output", key}); err == nil {
		t.Fatal("overwrote key")
	}
	config := filepath.Join(dir, "config.toml")
	database := filepath.Join(dir, "data.db")
	body := "[server]\nlisten='127.0.0.1:3001'\npublic_origin='https://git.example'\nbase_path='/-/plus'\n[gitea]\nbase_url='http://127.0.0.1:3000'\n[storage]\ndatabase='" + database + "'\n"
	if err := os.WriteFile(config, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, "backup.db")
	if err := run([]string{"backup", "--config", config, "--output", backup}); err == nil {
		t.Fatal("backed up a missing database")
	}
	if err := run([]string{"migrate", "--config", config}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"backup", "--config", config, "--output", backup}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(backup)
	if err != nil || !strings.HasPrefix(string(data), "SQLite format 3") {
		t.Fatalf("invalid backup: %v", err)
	}
	if err := run([]string{"backup", "--config", config, "--output", backup}); err == nil {
		t.Fatal("overwrote backup")
	}
}
