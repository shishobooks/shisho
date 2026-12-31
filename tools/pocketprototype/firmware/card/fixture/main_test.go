package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParagraphs(t *testing.T) {
	t.Parallel()
	got, err := paragraphs(strings.NewReader("<html><h1>heading</h1><p class='x'> First <em>two</em>’s   <span>words</span></p><p>Another <i>one</i>.</p></html>"))
	if err != nil || got != "First *two*’s words\nAnother *one*." {
		t.Fatalf("unexpected passage %q, %v", got, err)
	}
	for _, s := range []string{"<p>broken", "<h1>empty</h1>", "<p>literal * star</p>"} {
		if _, err := paragraphs(strings.NewReader(s)); err == nil {
			t.Fatalf("accepted %q", s)
		}
	}
}

func TestInputNames(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"/private/file", "BOOKS/../file", "f\\n.h", "a:b", "file\nname", "a\"b"} {
		if validName(s) {
			t.Fatalf("accepted %q", s)
		}
	}
	if !validName("BOOKS/A Book.epub") {
		t.Fatal("rejected a valid name")
	}
}

func TestPrepare(t *testing.T) {
	t.Parallel()
	source, out := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(out, "main"), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(source, "Sample Book.epub"))
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(f)
	for name, body := range map[string]string{
		"page.xhtml":  "<p>Private <em>passage</em></p>",
		"large.xhtml": "<p>valid</p>" + strings.Repeat(" ", 128*1024),
	} {
		w, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	files := []string{"Sample Book.epub", "R.ttf", "I.ttf", "B.ttf", "BI.ttf"}
	for _, file := range files[1:] {
		if err := os.WriteFile(filepath.Join(source, file), []byte("123456789"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := prepare(out, source, "page.xhtml", files); err != nil {
		t.Fatal(err)
	}
	header, err := os.ReadFile(filepath.Join(out, "main", "fixture.h"))
	if err != nil || strings.Count(string(header), "0xcbf43926") != 4 || strings.Contains(string(header), "Private") {
		t.Fatalf("invalid manifest %q, %v", header, err)
	}
	passage, err := os.ReadFile(filepath.Join(out, "passage.txt"))
	if err != nil || string(passage) != "Private *passage*" {
		t.Fatalf("incorrect reference %q, %v", passage, err)
	}
	if err := prepare(out, source, "@book", files); err != nil {
		t.Fatal(err)
	}
	header, err = os.ReadFile(filepath.Join(out, "main", "fixture.h"))
	if err != nil || !strings.Contains(string(header), `chapter[] = ""`) || strings.Contains(string(header), "page.xhtml") {
		t.Fatalf("expected discovery on the device, got %q, %v", header, err)
	}
	if err := prepare(out, source, "large.xhtml", files); err == nil {
		t.Fatal("accepted a chapter exceeding the device limit")
	}
}

func TestTripInventory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"B", "A", ".DS_Store"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("123456789"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := inventory(dir)
	if err != nil || got != "{\"/A\", 9, 0xcbf43926},\n{\"/B\", 9, 0xcbf43926},\n" {
		t.Fatalf("inventory %q, %v", got, err)
	}
	if err := os.Symlink("A", filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	if _, err = inventory(dir); err == nil {
		t.Fatal("accepted symlink")
	}
}
