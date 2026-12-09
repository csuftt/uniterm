package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The built-in AI agent's read_file / list_dir tools hit the workstation's
// own filesystem — the machine uniTerm runs on — which no other agent tool
// addresses directly (terminal sessions may be connected to remote hosts).
// Server builds confine paths through confineLocalPath; desktop is
// unrestricted. Both tools are read-only by design: the agent mutates local
// files only through shell commands in a terminal session.

const (
	// agentFileReadCap bounds one read_file call. The frontend keeps only the
	// head/tail of oversized tool results (capToolResult), so reading more
	// than the model can ever see would just waste memory.
	agentFileReadCap = 256 * 1024
	// agentDirEntryCap bounds one list_dir call; beyond it the listing is
	// flagged truncated.
	agentDirEntryCap = 2000
	// agentBinaryScanLen is how much of a file read_file scans for NUL bytes
	// before declaring it binary.
	agentBinaryScanLen = 8192
)

// AgentLocalFile is the payload of the agent's read_file tool.
type AgentLocalFile struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated"`
}

// AgentDirEntry is one row of the agent's list_dir tool.
type AgentDirEntry struct {
	Name  string `json:"name"`
	IsDir bool   `json:"isDir"`
	Size  int64  `json:"size"`
}

// AgentDirListing is the payload of the agent's list_dir tool.
type AgentDirListing struct {
	Path      string          `json:"path"`
	Entries   []AgentDirEntry `json:"entries"`
	Truncated bool            `json:"truncated"`
}

// resolveAgentPath normalizes a model-supplied path: trims space, expands a
// leading ~ to the user home, and rejects relative paths (the agent has no
// meaningful working directory, so a silent CWD fallback would mislead it).
func resolveAgentPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("path is empty")
	}
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot resolve ~: %w", err)
		}
		rest := ""
		if len(path) > 1 {
			rest = filepath.FromSlash(path[2:])
		}
		path = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("path %q is relative; read_file/list_dir need an absolute path", path)
	}
	return path, nil
}

// ReadLocalFile reads a local text file for the agent's read_file tool.
// Files over agentFileReadCap are returned truncated (flagged); files with a
// NUL byte in the scanned head are rejected as binary.
func (a *App) ReadLocalFile(path string) (AgentLocalFile, error) {
	path, err := resolveAgentPath(path)
	if err != nil {
		return AgentLocalFile{}, err
	}
	path, err = a.confineLocalPath(path)
	if err != nil {
		return AgentLocalFile{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return AgentLocalFile{}, err
	}
	if info.IsDir() {
		return AgentLocalFile{}, fmt.Errorf("%s is a directory; use list_dir", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return AgentLocalFile{}, err
	}
	defer f.Close()
	buf := make([]byte, agentFileReadCap+1)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return AgentLocalFile{}, err
	}
	data := buf[:n]
	truncated := n > agentFileReadCap
	if truncated {
		data = data[:agentFileReadCap]
	}
	scan := data
	if len(scan) > agentBinaryScanLen {
		scan = scan[:agentBinaryScanLen]
	}
	if bytes.IndexByte(scan, 0) >= 0 {
		return AgentLocalFile{}, fmt.Errorf("%s looks like a binary file; read_file only returns text", path)
	}
	return AgentLocalFile{
		Path:      path,
		Size:      info.Size(),
		Content:   string(data),
		Truncated: truncated,
	}, nil
}

// ListLocalDir lists one directory level for the agent's list_dir tool.
// Directories sort first, then names, case-insensitively; entries beyond
// agentDirEntryCap are dropped (flagged). Per-entry stat errors are skipped.
func (a *App) ListLocalDir(path string) (AgentDirListing, error) {
	path, err := resolveAgentPath(path)
	if err != nil {
		return AgentDirListing{}, err
	}
	path, err = a.confineLocalPath(path)
	if err != nil {
		return AgentDirListing{}, err
	}
	dirEntries, err := os.ReadDir(path)
	if err != nil {
		return AgentDirListing{}, err
	}
	entries := make([]AgentDirEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		entry := AgentDirEntry{Name: de.Name(), IsDir: de.IsDir()}
		if info, err := de.Info(); err == nil {
			entry.Size = info.Size()
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	truncated := false
	if len(entries) > agentDirEntryCap {
		entries = entries[:agentDirEntryCap]
		truncated = true
	}
	return AgentDirListing{Path: path, Entries: entries, Truncated: truncated}, nil
}
