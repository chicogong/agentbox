package watcher

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chicogong/agentbox/internal/snapshot"
	"github.com/fsnotify/fsnotify"
)

// Watcher 后台文件监听守护器
type Watcher struct {
	workspace string
	engine    snapshot.Engine
}

// NewWatcher 创建工作区监听器
func NewWatcher(workspace string) (*Watcher, error) {
	abs, err := filepath.Abs(workspace)
	if err != nil {
		return nil, err
	}
	return &Watcher{
		workspace: abs,
		engine:    snapshot.New(),
	}, nil
}

// Watch 启动监听（阻塞运行），在工作区发生批量写变更时经 200ms 防抖后自动创建 CoW 快照
func (w *Watcher) Watch() error {
	fsWatcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("create fsnotify watcher: %w", err)
	}
	defer fsWatcher.Close()

	debouncer := NewDebouncer(200*time.Millisecond, func() {
		snap, err := w.engine.Create(w.workspace, "auto-watch")
		if err != nil {
			fmt.Printf("⚠️ Auto snapshot error: %v\n", err)
			return
		}
		fmt.Printf("📸 Auto snapshot created: %s (ID: %s)\n", snap.Label, snap.ID)
	})

	err = filepath.Walk(w.workspace, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		name := info.Name()
		if info.IsDir() && (name == ".git" || name == "node_modules" || name == "vendor" || name == ".agentbox") {
			return filepath.SkipDir
		}
		if info.IsDir() {
			return fsWatcher.Add(path)
		}
		return nil
	})

	if err != nil {
		return fmt.Errorf("walk workspace for watching: %w", err)
	}

	fmt.Printf("👀 AgentBox Watcher active on: %s\n", w.workspace)

	for {
		select {
		case event, ok := <-fsWatcher.Events:
			if !ok {
				return nil
			}
			if event.Has(fsnotify.Write) || event.Has(fsnotify.Create) || event.Has(fsnotify.Remove) {
				if !strings.Contains(event.Name, ".agentbox") && !strings.Contains(event.Name, ".git") {
					debouncer.Trigger()
				}
			}
		case err, ok := <-fsWatcher.Errors:
			if !ok {
				return nil
			}
			fmt.Printf("⚠️ Watcher error: %v\n", err)
		}
	}
}
