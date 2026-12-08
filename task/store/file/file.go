// Package file is a task store which keeps each task in a JSON file, named
// for its id, in a directory
package file

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	schema "github.com/mutablelogic/go-whisper/schema"
	task "github.com/mutablelogic/go-whisper/task"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Store keeps each task in the file <id>.json in its directory. It reads
// the files for each call, so it sees changes made elsewhere: an update of a
// task changed since it was read is a conflict.
type Store struct {
	dir string
	mu  sync.Mutex // Each change is read, checked and written in one step
}

var _ task.Store = (*Store)(nil)

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const ext = ".json"

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// New returns a store of the tasks in dir, which is created when it isn't
// there
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// CreateTask creates a queued task of the kind
func (s *Store) CreateTask(ctx context.Context, kind string, request json.RawMessage) (*schema.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	} else if kind == "" {
		return nil, httpresponse.ErrBadRequest.With("no kind")
	} else if len(request) > 0 && !json.Valid(request) {
		return nil, httpresponse.ErrBadRequest.With("request isn't JSON")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t := &schema.Task{
		Id:       uuid.New(),
		Serial:   1,
		Kind:     kind,
		Request:  request,
		State:    schema.StateQueued,
		QueuedAt: time.Now(),
	}
	if err := s.write(t); err != nil {
		return nil, err
	}
	return t, nil
}

// GetTask returns a task
func (s *Store) GetTask(ctx context.Context, id uuid.UUID) (*schema.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read(id)
}

// ListTasks returns the tasks which match the request, in the order they
// were queued
func (s *Store) ListTasks(ctx context.Context, req schema.TaskListRequest) (*schema.TaskList, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var tasks []*schema.Task
	for _, entry := range entries {
		id, ok := taskId(entry)
		if !ok {
			continue
		}
		t, err := s.read(id)
		if errors.Is(err, httpresponse.ErrNotFound) {
			continue // Deleted since the directory was read
		} else if err != nil {
			return nil, err
		}
		if req.Match(t) {
			tasks = append(tasks, t)
		}
	}
	slices.SortFunc(tasks, func(a, b *schema.Task) int {
		return cmp.Or(a.QueuedAt.Compare(b.QueuedAt), strings.Compare(a.Id.String(), b.Id.String()))
	})

	list := &schema.TaskList{TaskListRequest: req, Count: uint64(len(tasks))}
	tasks = tasks[min(req.Offset, uint64(len(tasks))):]
	if req.Limit != nil {
		tasks = tasks[:min(*req.Limit, uint64(len(tasks)))]
	}
	list.Body = tasks
	return list, nil
}

// UpdateTask replaces a task, when its serial is the stored one
func (s *Store) UpdateTask(ctx context.Context, t *schema.Task) (*schema.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	} else if t == nil {
		return nil, httpresponse.ErrBadRequest.With("no task")
	} else if !t.State.Valid() {
		return nil, httpresponse.ErrBadRequest.Withf("invalid state %q", t.State)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.read(t.Id)
	if err != nil {
		return nil, err
	} else if t.Serial != old.Serial {
		return nil, httpresponse.ErrConflict.Withf("task %v was updated: serial %d, not %d", t.Id, old.Serial, t.Serial)
	}
	updated := *t
	updated.Serial, updated.Kind, updated.Request, updated.QueuedAt = old.Serial+1, old.Kind, old.Request, old.QueuedAt
	if err := s.write(&updated); err != nil {
		return nil, err
	}
	return s.read(t.Id)
}

// DeleteTask deletes a task, when its serial is the stored one
func (s *Store) DeleteTask(ctx context.Context, id uuid.UUID, serial uint64) (*schema.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.read(id)
	if err != nil {
		return nil, err
	} else if t.Serial != serial {
		return nil, httpresponse.ErrConflict.Withf("task %v was updated: serial %d, not %d", id, t.Serial, serial)
	} else if err := os.Remove(s.path(id)); err != nil {
		return nil, err
	}
	return t, nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// path returns the path of a task's file
func (s *Store) path(id uuid.UUID) string {
	return filepath.Join(s.dir, id.String()+ext)
}

// read reads a task's file
func (s *Store) read(id uuid.UUID) (*schema.Task, error) {
	data, err := os.ReadFile(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, httpresponse.ErrNotFound.Withf("task %v", id)
	} else if err != nil {
		return nil, err
	}
	var t schema.Task
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, httpresponse.ErrInternalError.Withf("%s: %v", s.path(id), err)
	} else if t.Id != id {
		return nil, httpresponse.ErrInternalError.Withf("%s: has the id %v", s.path(id), t.Id)
	}
	return &t, nil
}

// write writes a task's file, through a temporary file, so it's never part
// written
func (s *Store) write(t *schema.Task) error {
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".task-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	} else if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path(t.Id))
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE FUNCTIONS

// taskId returns the id of a task's file, or false when the entry isn't one
func taskId(entry fs.DirEntry) (uuid.UUID, bool) {
	name, ok := strings.CutSuffix(entry.Name(), ext)
	if !ok || !entry.Type().IsRegular() {
		return uuid.UUID{}, false
	}
	id, err := uuid.Parse(name)
	return id, err == nil && id.String() == name
}
