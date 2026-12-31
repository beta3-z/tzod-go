package catalog

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"tzod/internal/mapfile"
	"tzod/internal/sim"
)

type Map struct {
	Name   string
	Data   []byte
	Parsed *mapfile.Map
	Packed []byte
	Hash   [32]byte
}

func Load(files fs.FS, name string) (Map, error) {
	data, err := fs.ReadFile(files, "maps/"+name+".tzod")
	if err != nil {
		return Map{}, err
	}
	m := Map{Name: name, Data: data, Hash: sha256.Sum256(data)}
	if m.Parsed, err = mapfile.Parse(data); err != nil {
		return Map{}, fmt.Errorf("map %q: %w", name, err)
	}
	if _, err := sim.NewWorld(m.Parsed, 0); err != nil {
		return Map{}, fmt.Errorf("map %q: %w", name, err)
	}
	return m, nil
}

func (m *Map) Pack() (err error) {
	m.Packed, err = mapfile.Pack(m.Data)
	return err
}

func All(files fs.FS) (maps []Map, refused error, err error) {
	found, err := fs.Glob(files, "maps/*.tzod")
	if err != nil {
		return nil, nil, err
	}
	for _, file := range found {
		m, err := Load(files, strings.TrimSuffix(path.Base(file), ".tzod"))
		if err == nil {
			err = m.Pack()
		}
		if err == nil && !slices.ContainsFunc(m.Parsed.Objects, func(o mapfile.Object) bool { return o.Class() == "respawn_point" }) {
			err = fmt.Errorf("map %q has no respawn points", m.Name)
		}
		if err != nil {
			refused = errors.Join(refused, err)
			continue
		}
		maps = append(maps, m)
	}
	if len(maps) == 0 {
		return nil, refused, errors.New("no maps to play")
	}
	slices.SortFunc(maps, func(a, b Map) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return maps, refused, nil
}
