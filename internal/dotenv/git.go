package dotenv

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// IsTracked reports whether path is present in the Git index of the repository
// containing it. It reads .git/index directly: the tool cannot shell out, and a
// credential write must be refused rather than guessed when the index cannot be
// read safely.
func IsTracked(path string) (bool, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false, err
	}
	root, gitDir, found, err := findGitDir(filepath.Dir(abs))
	if err != nil || !found {
		return false, err
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return false, nil
	}
	entries, err := readIndex(filepath.Join(gitDir, "index"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return entries[filepath.ToSlash(rel)], nil
}

// findGitDir walks up from start to the first .git. Parent traversal is for the
// repository index only; the .env itself is still read/written from the target
// path, never a parent.
func findGitDir(start string) (root, gitDir string, found bool, err error) {
	for dir := start; ; dir = filepath.Dir(dir) {
		dotGit := filepath.Join(dir, ".git")
		info, statErr := os.Stat(dotGit)
		if statErr == nil {
			if info.IsDir() {
				return dir, dotGit, true, nil
			}
			data, readErr := os.ReadFile(dotGit)
			if readErr != nil {
				return "", "", false, readErr
			}
			line := strings.TrimSpace(string(data))
			if !strings.HasPrefix(line, "gitdir:") {
				return "", "", false, fmt.Errorf("%s is not a gitdir pointer", dotGit)
			}
			target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
			if !filepath.IsAbs(target) {
				target = filepath.Join(dir, target)
			}
			return dir, filepath.Clean(target), true, nil
		}
		if !errors.Is(statErr, os.ErrNotExist) {
			return "", "", false, statErr
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", false, nil
		}
	}
}

// readIndex reads the path names of a version 2 or 3 Git index. Version 4 uses
// prefix compression; rather than risk a wrong answer, it is an error and init
// refuses to write the credential.
func readIndex(path string) (map[string]bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 12 || string(data[:4]) != "DIRC" {
		return nil, fmt.Errorf("%s is not a Git index", path)
	}
	version := binary.BigEndian.Uint32(data[4:8])
	if version != 2 && version != 3 {
		return nil, fmt.Errorf("unsupported Git index version %d", version)
	}
	count := int(binary.BigEndian.Uint32(data[8:12]))
	if count > (len(data)-12)/64 {
		return nil, fmt.Errorf("git index entry count %d does not fit the file", count)
	}
	entries := make(map[string]bool, count)
	offset := 12
	for index := 0; index < count; index++ {
		if offset+62 > len(data) {
			return nil, fmt.Errorf("truncated Git index at entry %d", index+1)
		}
		flags := binary.BigEndian.Uint16(data[offset+60 : offset+62])
		// Index v3 may add a 16-bit extended-flags field before the path
		// (skip-worktree / intent-to-add). CE_EXTENDED (0x4000) in the main
		// flags says it is present. Reading the path two bytes early turns
		// `.env` into a different byte string, which would let a tracked
		// credential file be overwritten.
		extra := 0
		if flags&0x4000 != 0 {
			extra = 2
		}
		nameLength := int(flags & 0x0FFF)
		nameStart := offset + 62 + extra
		if nameStart > len(data) {
			return nil, fmt.Errorf("truncated Git index entry %d", index+1)
		}
		nameEnd := nameStart + nameLength
		if nameLength == 0x0FFF {
			nul := bytes.IndexByte(data[nameStart:], 0)
			if nul < 0 {
				return nil, fmt.Errorf("unterminated Git index path at entry %d", index+1)
			}
			nameEnd = nameStart + nul
		}
		if nameEnd > len(data) {
			return nil, fmt.Errorf("truncated Git index path at entry %d", index+1)
		}
		entries[string(data[nameStart:nameEnd])] = true
		offset += (62 + extra + (nameEnd - nameStart) + 8) &^ 7
	}
	return entries, nil
}
