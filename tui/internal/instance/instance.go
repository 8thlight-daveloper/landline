package instance

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
)

const (
	MaxLength  = 128
	hashLength = 32

	darwinSocketLimit = 103
	otherSocketLimit  = 107
)

var (
	ErrMissing = errors.New("an instance id is required")
	ErrInvalid = errors.New("an instance id is 1 to 128 printable ASCII bytes")
)

type Paths struct {
	Folder string
	Socket string
	Lock   string
}

func Valid(id string) bool {
	if len(id) < 1 || len(id) > MaxLength {
		return false
	}
	for i := 0; i < len(id); i++ {
		if id[i] < 0x20 || id[i] > 0x7e {
			return false
		}
	}
	return true
}

func Resolve(flag, variable string) (string, error) {
	for _, candidate := range []string{flag, variable} {
		if candidate == "" {
			continue
		}
		if !Valid(candidate) {
			return "", ErrInvalid
		}
		return candidate, nil
	}
	return "", ErrMissing
}

func Hash(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])[:hashLength]
}

func PathsFor(home, id string) Paths {
	folder := filepath.Join(home, ".local", "share", "landline", "navigators")
	hash := Hash(id)
	return Paths{
		Folder: folder,
		Socket: filepath.Join(folder, hash+".sock"),
		Lock:   filepath.Join(folder, hash+".lock"),
	}
}

func SocketLimit(goos string) int {
	if goos == "darwin" {
		return darwinSocketLimit
	}
	return otherSocketLimit
}

func CheckSocketLength(path string, limit int) error {
	if len(path) > limit {
		return fmt.Errorf("the socket path %s is longer than the limit of %d bytes", path, limit)
	}
	return nil
}
