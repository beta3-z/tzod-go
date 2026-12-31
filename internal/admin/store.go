package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"uuid"
)

const (
	pathFile     = "admin-path"
	settingsFile = "settings.json"
)

type Store struct {
	dir, path string
}

type settings struct {
	Rooms *int `json:"rooms"`
}

func OpenStore(dir string, log *slog.Logger) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	file := filepath.Join(dir, pathFile)
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		s.path = uuid.NewV4().String()
		if err := s.write(pathFile, []byte(s.path+"\n")); err != nil {
			return nil, err
		}
		log.Info("the admin page has a new address, keep it secret", "path", "/"+s.path+"/")
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	s.path = strings.TrimSpace(string(data))
	if id, err := uuid.Parse(s.path); err != nil || id.String() != s.path || id == uuid.Nil() || id == uuid.Max() {
		return nil, fmt.Errorf("%s has a wrong path, delete the file to get a new one", file)
	}
	return s, os.Chmod(file, 0o600)
}

func (s *Store) Path() string { return s.path }

func (s *Store) Rooms(usual, most int) (int, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, settingsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return usual, nil
	}
	var saved settings
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	if err != nil || saved.Rooms == nil {
		return usual, err
	}
	return min(max(0, *saved.Rooms), most), nil
}

func (s *Store) SaveRooms(n int) error {
	data, err := json.Marshal(settings{Rooms: &n})
	if err != nil {
		return err
	}
	return s.write(settingsFile, data)
}

func (s *Store) write(name string, data []byte) error {
	f, err := os.CreateTemp(s.dir, name+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(s.dir, name))
}
