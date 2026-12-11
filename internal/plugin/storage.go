package plugin

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/MoeForge/moejs"
)

// A plugin opting in to local_storage may persist up to 1 MiB in its profile.
// Keys stay inside this JSON document. Instances sharing a profile serialize
// updates, including compare-and-set writes from concurrent plugin workers.
const pluginStorageQuota = 1 << 20

var pluginStorageMu sync.Mutex

type pluginStorage struct {
	path   string
	memory map[string]string
}

func (s *pluginStorage) configure(profile, id string) {
	pluginStorageMu.Lock()
	defer pluginStorageMu.Unlock()
	path := ""
	if profile != "" {
		path = filepath.Join(profile, id+"-storage.json")
	}
	if s.path != path {
		s.memory = nil
	}
	s.path = path
}

func (s *pluginStorage) readLocked() (map[string]string, error) {
	if s.path == "" {
		return s.memory, nil
	}
	f, err := os.Open(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, pluginStorageQuota+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > pluginStorageQuota {
		return nil, errors.New("plugin: local storage exceeds 1 MiB")
	}
	var values map[string]string
	err = json.Unmarshal(raw, &values)
	return values, err
}

func (s *pluginStorage) jsGet(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	key, err := jsArgToString(r, args, 0)
	if err != nil {
		return moejs.Undefined(), err
	}
	pluginStorageMu.Lock()
	defer pluginStorageMu.Unlock()
	values, err := s.readLocked()
	if err != nil {
		return moejs.Undefined(), err
	}
	if v, ok := values[key]; ok {
		return moejs.String(v), nil
	}
	return moejs.Undefined(), nil
}

// storageSet(key, value[, previous]) returns false if the previous value no
// longer matches. Passing null/undefined as the previous value means absent.
func (s *pluginStorage) jsSet(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	key, err := jsArgToString(r, args, 0)
	if err != nil {
		return moejs.Undefined(), err
	}
	if len(key) == 0 || len(key) > 128 {
		return moejs.Undefined(), errors.New("plugin: invalid storage key length")
	}
	value, err := jsArgToString(r, args, 1)
	if err != nil {
		return moejs.Undefined(), err
	}
	if len(value) > pluginStorageQuota {
		return moejs.Undefined(), errors.New("plugin: local storage exceeds 1 MiB")
	}
	previous, err := jsArgToString(r, args, 2)
	if err != nil {
		return moejs.Undefined(), err
	}

	pluginStorageMu.Lock()
	defer pluginStorageMu.Unlock()
	values, err := s.readLocked()
	if err != nil {
		return moejs.Undefined(), err
	}
	old, found := values[key]
	if len(args) >= 3 && (found == args[2].IsNullish() || old != previous) {
		return moejs.Bool(false), nil
	}
	if s.path == "" {
		values = maps.Clone(values)
	}
	if values == nil {
		values = make(map[string]string)
	}
	if moejs.Arg(args, 1).IsNullish() {
		delete(values, key)
	} else {
		values[strings.Clone(key)] = strings.Clone(value)
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return moejs.Undefined(), err
	}
	if len(raw) > pluginStorageQuota {
		return moejs.Undefined(), errors.New("plugin: local storage exceeds 1 MiB")
	}
	if s.path == "" {
		s.memory = values
	} else if err := writeFileAtomic0600(s.path, raw); err != nil {
		return moejs.Undefined(), err
	}
	return moejs.Bool(true), nil
}
