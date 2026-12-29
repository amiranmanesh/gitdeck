package accounts

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var errNoSecret = errors.New("no saved token")

type secretStore interface {
	get(id string) (string, error)
	put(id string, token string) error
	del(id string) error
}

// newSecretStore uses the macOS keychain. GITDECK_SECRETS=file keeps the tokens in
// mode 0600 files below home instead, for tests and sessions without a keychain.
func newSecretStore(home string) secretStore {
	if os.Getenv("GITDECK_SECRETS") == "file" {
		return fileStore{dir: filepath.Join(home, "secrets")}
	}
	return keychain{}
}

// Base64 keeps quotes and spaces away from the command line of `security -i`.
func encode(token string) string { return base64.RawURLEncoding.EncodeToString([]byte(token)) }

func decode(v string) (string, error) {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(v))
	return string(b), err
}

type keychain struct{}

const keychainService = "GitDeck"

func security(stdin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/security", args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &se
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("keychain: %s", strings.TrimSpace(se.String()+" "+err.Error()))
	}
	return out.String(), nil
}

func (keychain) get(id string) (string, error) {
	out, err := security("", "find-generic-password", "-s", keychainService, "-a", id, "-w")
	if err != nil {
		if strings.Contains(err.Error(), "could not be found") {
			return "", errNoSecret
		}
		return "", err
	}
	return decode(out)
}

func (k keychain) put(id string, token string) error {
	v := encode(token)
	if len(v) > 3500 { // `security -i` cuts longer lines
		return errors.New("that token is too long for the keychain")
	}
	// The value goes through stdin: arguments are visible to every process on the Mac.
	if _, err := security(fmt.Sprintf("add-generic-password -U -s %s -a %s -w %s\n", keychainService, id, v), "-i"); err != nil {
		return err
	}
	if got, err := k.get(id); err != nil || got != token {
		return errors.New("the keychain did not save the token; unlock the login keychain and try again")
	}
	return nil
}

func (keychain) del(id string) error {
	_, err := security("", "delete-generic-password", "-s", keychainService, "-a", id)
	if err != nil && strings.Contains(err.Error(), "could not be found") {
		return nil
	}
	return err
}

type fileStore struct{ dir string }

func (f fileStore) get(id string) (string, error) {
	b, err := os.ReadFile(filepath.Join(f.dir, id))
	if errors.Is(err, os.ErrNotExist) {
		return "", errNoSecret
	}
	if err != nil {
		return "", err
	}
	return decode(string(b))
}

func (f fileStore) put(id string, token string) error {
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(f.dir, id+".tmp")
	if err := os.WriteFile(tmp, []byte(encode(token)), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(f.dir, id))
}

func (f fileStore) del(id string) error {
	err := os.Remove(filepath.Join(f.dir, id))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
