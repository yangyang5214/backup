package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const md5IndexFile = "object-md5.json"

// objectMD5IndexPath 返回 ~/.backup/object-md5.json
func objectMD5IndexPath() string {
	h := mustHome()
	return filepath.Join(h, ".backup", md5IndexFile)
}

func indexKey(bucket, objectKey string) string {
	return bucket + "|" + objectKey
}

type md5IndexFileData struct {
	Version int                    `json:"version"`
	Entries map[string]md5IndexRow `json:"entries"`
}

type md5IndexRow struct {
	MD5  string `json:"md5"`
	Size int64  `json:"size"`
}

type MD5Index struct {
	path string
	Data md5IndexFileData
}

func loadMD5Index(path string) (*MD5Index, error) {
	idx := &MD5Index{
		path: path,
		Data: md5IndexFileData{
			Version: 1,
			Entries: make(map[string]md5IndexRow),
		},
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return idx, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return idx, nil
	}
	if err := json.Unmarshal(b, &idx.Data); err != nil {
		return nil, fmt.Errorf("解析 %s: %w", path, err)
	}
	if idx.Data.Entries == nil {
		idx.Data.Entries = make(map[string]md5IndexRow)
	}
	if idx.Data.Version == 0 {
		idx.Data.Version = 1
	}
	return idx, nil
}

func (idx *MD5Index) save() error {
	if idx == nil {
		return nil
	}
	idx.Data.Version = 1
	b, err := json.MarshalIndent(idx.Data, "", "  ")
	if err != nil {
		return err
	}
	tmp := idx.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, idx.path)
}

// shouldSkipByMD5Index：在已拿到本地 md5Hex 与 st 的前提下，与索引比对。
func (idx *MD5Index) shouldSkipByMD5Index(bucket, objectKey string, st os.FileInfo, md5hex string, force bool) bool {
	if force || idx == nil {
		return false
	}
	k := indexKey(bucket, objectKey)
	e, ok := idx.Data.Entries[k]
	if !ok {
		return false
	}
	if e.Size != st.Size() {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(e.MD5), strings.TrimSpace(md5hex))
}

func (idx *MD5Index) setEntry(bucket, objectKey, md5hex string, size int64) {
	if idx == nil {
		return
	}
	k := indexKey(bucket, objectKey)
	idx.Data.Entries[k] = md5IndexRow{MD5: strings.ToLower(md5hex), Size: size}
}
