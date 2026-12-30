package client

import (
	"crypto/sha256"
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"
	"unicode"

	"tzod/internal/mapfile"
	"tzod/internal/server"
	"tzod/internal/sim"
)

func mapPath(name string) string { return "maps/" + name + ".tzod" }

func (a *assets) findMaps() error {
	list := func(files fs.FS) ([]string, error) {
		if files == nil {
			return nil, nil
		}
		found, err := fs.Glob(files, "maps/*.tzod")
		for i, f := range found {
			found[i] = strings.TrimSuffix(path.Base(f), ".tzod")
		}
		return found, err
	}
	stock, err := list(a.data)
	if err != nil {
		return err
	}
	if a.ownMaps, err = list(a.user); err != nil {
		return err
	}
	a.maps = append(stock, a.ownMaps...)
	slices.SortFunc(a.maps, func(x, y string) int { return strings.Compare(strings.ToLower(x), strings.ToLower(y)) })
	a.maps = slices.Compact(a.maps)
	return nil
}

func (a *assets) mapVersions(file string) [][]byte {
	var found [][]byte
	if a.draft != nil && file == mapPath(a.draft.Name) {
		found = append(found, a.draft.Data)
	}
	for _, files := range []fs.FS{a.user, a.data} {
		if files == nil {
			continue
		}
		if data, err := fs.ReadFile(files, file); err == nil {
			found = append(found, data)
		}
	}
	return found
}

func (a *assets) sameMap(file string, hash [32]byte) []byte {
	if data := a.received[hash]; data != nil {
		return data
	}
	for _, data := range a.mapVersions(file) {
		if sha256.Sum256(data) == hash {
			return data
		}
	}
	return nil
}

func (a *assets) readMap(name string) ([]byte, error) {
	found := a.mapVersions(mapPath(name))
	if len(found) == 0 {
		return nil, errors.New(a.trf("no map %q", name))
	}
	return found[0], nil
}

func (a *assets) isStock(name string) bool {
	_, err := fs.Stat(a.data, mapPath(name))
	return err == nil
}

func (a *assets) hasOwn(name string) bool {
	if a.user == nil {
		return false
	}
	_, err := fs.Stat(a.user, mapPath(name))
	return err == nil
}

func playable(data []byte) error {
	m, err := mapfile.Parse(data)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(m.Objects, func(o mapfile.Object) bool { return o.Class() == "respawn_point" }) {
		return errors.New("the map has no respawn points")
	}
	_, err = sim.NewWorld(m, 0)
	return err
}

func (a *assets) mapRotation(name string, public bool) ([]server.MapFile, error) {
	var list []server.MapFile
	first := max(0, slices.Index(a.maps, name))
	for i := range a.maps {
		name := a.maps[(first+i)%len(a.maps)]
		data, err := a.readMap(name)
		if err == nil && slices.Contains(a.ownMaps, name) {
			if err = playable(data); err == nil && public {
				_, err = mapfile.Pack(data)
			}
		}
		if err != nil {
			if i == 0 {
				return nil, err
			}
			continue
		}
		list = append(list, server.MapFile{Name: name, Data: data})
	}
	return list, nil
}

func (a *assets) checkMapName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("Enter a name")
	case name != strings.TrimSpace(name) || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\:*?"<>|[]`) || strings.ContainsFunc(name, unicode.IsControl):
		return errors.New("The name has characters that cannot be used")
	case a.isStock(name):
		return errors.New("The game has a map with this name, choose another one")
	}
	return nil
}
