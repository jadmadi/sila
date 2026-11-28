package loaders

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type fileStatEntry struct {
	modTimeNano    int64
	size           int64
	walModTimeNano int64
	walSize        int64
	watermark      string
	maxTime        time.Time
	maxInt         int64
	maxFloat       float64
	sessionID      string
	cwd            string
}

var (
	fileStatMu    sync.RWMutex
	fileStatCache = make(map[string]fileStatEntry)
)

func statCacheKey(tool, path string, project *string) string {
	proj := ""
	if project != nil {
		proj = *project
	}
	return tool + "\x00" + filepath.Clean(path) + "\x00" + proj
}

func fileStatSignature(path string) (modNano int64, size int64, mtime time.Time, ok bool) {
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		return 0, 0, time.Time{}, false
	}
	return fi.ModTime().UnixNano(), fi.Size(), fi.ModTime(), true
}

func sqliteStatSignature(dbPath string) (modNano, size, walModNano, walSize int64, ok bool) {
	fi, err := os.Stat(dbPath)
	if err != nil || fi.IsDir() {
		return 0, 0, 0, 0, false
	}
	modNano = fi.ModTime().UnixNano()
	size = fi.Size()
	if walFi, werr := os.Stat(dbPath + "-wal"); werr == nil && !walFi.IsDir() {
		walModNano = walFi.ModTime().UnixNano()
		walSize = walFi.Size()
	}
	return modNano, size, walModNano, walSize, true
}

func shouldSkipUnchangedFileTime(tool, path string, project *string, wm string, wmTime time.Time) (int64, int64, bool) {
	if wm == "" || wmTime.IsZero() {
		modNano, size, _, ok := fileStatSignature(path)
		if !ok {
			return 0, 0, false
		}
		return modNano, size, false
	}
	modNano, size, mtime, ok := fileStatSignature(path)
	if !ok {
		return 0, 0, false
	}
	key := statCacheKey(tool, path, project)
	fileStatMu.RLock()
	entry, found := fileStatCache[key]
	fileStatMu.RUnlock()
	if found && entry.modTimeNano == modNano && entry.size == size {
		if tool == "agy" {
			// agy uses strict '>' (r.CreatedAt <= watermark is skipped), so equal watermark is 0 messages.
			if entry.watermark == wm || (!entry.maxTime.IsZero() && !wmTime.Before(entry.maxTime)) {
				return modNano, size, true
			}
		} else {
			// claude-code uses inclusive '>=' (!ts.Before(wmTime)), so only files strictly older than wmTime can be skipped.
			if !entry.maxTime.IsZero() && wmTime.After(entry.maxTime) {
				return modNano, size, true
			}
		}
	}
	// On cold start with a real calendar watermark (year >= 2020), skip files whose
	// filesystem mtime is more than 24 hours older than the watermark.
	if wmTime.Year() >= 2020 && mtime.Add(24*time.Hour).Before(wmTime) {
		recordFileStatTime(tool, path, project, modNano, size, wm, wmTime)
		return modNano, size, true
	}
	return modNano, size, false
}

func recordFileStatTime(tool, path string, project *string, modNano, size int64, wm string, maxTime time.Time) {
	if modNano == 0 && size == 0 {
		return
	}
	key := statCacheKey(tool, path, project)
	fileStatMu.Lock()
	fileStatCache[key] = fileStatEntry{
		modTimeNano: modNano,
		size:        size,
		watermark:   wm,
		maxTime:     maxTime,
	}
	fileStatMu.Unlock()
}

func shouldSkipUnchangedFileMicro(tool, path string, project *string, wm string, thresholdMicro int64) (int64, int64, bool) {
	modNano, size, mtime, ok := fileStatSignature(path)
	if !ok {
		return 0, 0, false
	}
	if wm == "" || thresholdMicro <= 0 {
		return modNano, size, false
	}
	key := statCacheKey(tool, path, project)
	fileStatMu.RLock()
	entry, found := fileStatCache[key]
	fileStatMu.RUnlock()
	if found && entry.modTimeNano == modNano && entry.size == size {
		// muse uses inclusive '>=' (rec.RecordedAt < threshold is skipped), so only files strictly older than thresholdMicro can be skipped.
		if thresholdMicro > entry.maxInt {
			return modNano, size, true
		}
	}
	// Epoch microseconds after year 2020 (> 1577836800000000)
	if thresholdMicro > 1_577_836_800_000_000 {
		wmTime := time.UnixMicro(thresholdMicro)
		if mtime.Add(24 * time.Hour).Before(wmTime) {
			recordFileStatMicro(tool, path, project, modNano, size, wm, thresholdMicro)
			return modNano, size, true
		}
	}
	return modNano, size, false
}

func recordFileStatMicro(tool, path string, project *string, modNano, size int64, wm string, maxMicro int64) {
	if modNano == 0 && size == 0 {
		return
	}
	key := statCacheKey(tool, path, project)
	fileStatMu.Lock()
	fileStatCache[key] = fileStatEntry{
		modTimeNano: modNano,
		size:        size,
		watermark:   wm,
		maxInt:      maxMicro,
	}
	fileStatMu.Unlock()
}

func shouldSkipUnchangedSQLite(tool, dbPath string, project *string, wm string, threshold int64) (modNano, size, walModNano, walSize int64, skip bool) {
	modNano, size, walModNano, walSize, ok := sqliteStatSignature(dbPath)
	if !ok || wm == "" || threshold <= 0 {
		return modNano, size, walModNano, walSize, false
	}
	key := statCacheKey(tool, dbPath, project)
	fileStatMu.RLock()
	entry, found := fileStatCache[key]
	fileStatMu.RUnlock()
	if found &&
		entry.modTimeNano == modNano &&
		entry.size == size &&
		entry.walModTimeNano == walModNano &&
		entry.walSize == walSize &&
		(entry.watermark == wm || threshold >= entry.maxInt) {
		return modNano, size, walModNano, walSize, true
	}
	return modNano, size, walModNano, walSize, false
}

func recordSQLiteStat(tool, dbPath string, project *string, modNano, size, walModNano, walSize int64, wm string, maxInt int64) {
	if modNano == 0 && size == 0 {
		return
	}
	key := statCacheKey(tool, dbPath, project)
	fileStatMu.Lock()
	fileStatCache[key] = fileStatEntry{
		modTimeNano:    modNano,
		size:           size,
		walModTimeNano: walModNano,
		walSize:        walSize,
		watermark:      wm,
		maxInt:         maxInt,
	}
	fileStatMu.Unlock()
}

// codexPeekSessionMeta reads only the first session_meta line of a rollout file
// so cold-start skips on old rollout files still populate cwdBySession.
func codexPeekSessionMeta(path string) (sessionID, cwd string) {
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	for i := 0; i < 5 && sc.Scan(); i++ {
		var meta struct {
			Type    string `json:"type"`
			Payload struct {
				ID  string `json:"id"`
				Cwd string `json:"cwd"`
			} `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &meta) == nil && meta.Type == "session_meta" && meta.Payload.ID != "" {
			return meta.Payload.ID, meta.Payload.Cwd
		}
	}
	return "", ""
}
