package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/marcellovictorino/tts-axi/internal/config"
)

// ModelFile is one downloaded model file with its pin; Path is relative to
// the model folder.
type ModelFile struct {
	Path   string
	Size   int64
	SHA256 string
}

// ModelSource is where a model's files come from. The zero value means the
// real host and pinned files; tests serve their own.
type ModelSource struct {
	BaseURL string // serves BaseURL/<Path>
	Files   []ModelFile
	// URLs maps a Path to where it comes from when that is not BaseURL/<Path>.
	URLs map[string]string
}

// pinFile is written into a model folder last, after every file verified.
const pinFile = ".pinned"

// pinnedInstalled reports whether every file is in place at its pinned size
// and the folder was marked complete by a verified download.
func pinnedInstalled(src ModelSource, dir string) bool {
	for _, f := range src.Files {
		fi, err := os.Stat(filepath.Join(dir, f.Path))
		if err != nil || fi.Size() != f.Size {
			return false
		}
	}
	_, err := os.Stat(filepath.Join(dir, pinFile))
	return err == nil
}

// installPinned downloads the files that are missing or the wrong size into
// dir, then marks it complete with stamp. A file is checked against its
// SHA-256 as it downloads, so a file that is present at the right size was
// verified when it arrived.
func (e *Engine) installPinned(ctx context.Context, src ModelSource, dir, what, stamp string) error {
	if pinnedInstalled(src, dir) {
		return nil
	}
	_ = os.Remove(filepath.Join(dir, pinFile))
	var total int64
	for _, f := range src.Files {
		total += f.Size
	}
	e.progress("downloading %s (%s)", what, sizeText(total))
	for _, f := range src.Files {
		dest := filepath.Join(dir, f.Path)
		if fi, err := os.Stat(dest); err == nil && fi.Size() == f.Size {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		url, ok := src.URLs[f.Path]
		if !ok {
			url = src.BaseURL + "/" + f.Path
		}
		part := dest + ".part"
		if err := e.download(ctx, url, part, asset{f.Path, f.Size, f.SHA256}, ""); err != nil {
			_ = os.Remove(part)
			return fmt.Errorf("downloading %s: %w", f.Path, err)
		}
		if err := os.Rename(part, dest); err != nil {
			return err
		}
	}
	return config.WriteFileAtomic(filepath.Join(dir, pinFile), []byte(stamp+"\n"), 0o644)
}

func sizeText(n int64) string {
	if n >= 1e9 {
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	}
	return fmt.Sprintf("%.0f MB", float64(n)/1e6)
}
