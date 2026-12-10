package sqlstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// mediaFile is a stored upload: a media row and its file under the media folder
// ($APP_DATA_DIR/media/<path>, served on /media/<path>).
type mediaFile struct {
	ID, Path string
}

// storeMedia writes data under dir as a flat name derived from the owner and the file name
// (letters, digits, dots and dashes, under 64 characters: the rule of /media/{file}) and inserts
// its media row. Call it inside the transaction that references the id; remove the file with
// removeMediaFiles if the transaction fails.
func storeMedia(ctx context.Context, dir, ownerType, ownerID, field, name, mime string, data []byte) (mediaFile, error) {
	if dir == "" {
		return mediaFile{}, fmt.Errorf("media: no media folder configured")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return mediaFile{}, err
	}
	var b [3]byte
	_, _ = rand.Read(b[:])
	flat := flatName(ownerID + "-" + hex.EncodeToString(b[:]) + "-" + name)
	if err := os.WriteFile(filepath.Join(dir, flat), data, 0o644); err != nil {
		return mediaFile{}, err
	}
	id, err := insert(ctx, "media", map[string]any{"path": flat, "original_name": name, "mime": mime, "size": len(data), "alt": "",
		"owner_type": ownerType, "owner_id": ownerID, "field": field})
	if err != nil {
		_ = os.Remove(filepath.Join(dir, flat))
		return mediaFile{}, err
	}
	return mediaFile{ID: id, Path: flat}, nil
}

// removeMediaFiles deletes files of the media folder (after a commit or a failed transaction).
func removeMediaFiles(dir string, paths ...string) {
	for _, p := range paths {
		if p != "" && !strings.ContainsAny(p, `/\`) {
			_ = os.Remove(filepath.Join(dir, p))
		}
	}
}

func flatName(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' {
			b.WriteRune(c)
		} else {
			b.WriteByte('-')
		}
	}
	out := b.String()
	if len(out) > 60 {
		ext := filepath.Ext(out)
		if len(ext) > 10 {
			ext = ""
		}
		out = out[:60-len(ext)] + ext
	}
	return strings.TrimLeft(out, ".")
}

// mediaURL is the public URL of a media file path.
func mediaURL(path string) string {
	if path == "" {
		return ""
	}
	return "/media/" + path
}
