// Package engram reads memories, and the judged relations between them, from
// the engram CLI. It only ever runs `engram export`, so it can never change
// engram's store.
package engram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Edcko/Mneme/v2/internal/ingest"
)

var _ ingest.Source = (*Source)(nil)

// Runner runs the engram executable bin with args and extra environment
// entries (KEY=VALUE, appended to the inherited environment). It returns the
// combined stdout and stderr. A non-nil error means the command could not run
// or exited non-zero. Runner must stop the command when ctx is cancelled.
type Runner func(ctx context.Context, bin string, args, env []string) ([]byte, error)

// Options configures a Source.
type Options struct {
	// Bin is the engram executable. Empty means "engram" from PATH.
	Bin string
	// Env holds extra KEY=VALUE entries appended to the child's environment.
	Env []string
	// Run runs the command. Nil means the real command runner; tests replace
	// it so they never need the real binary.
	Run Runner
}

// Source implements ingest.Source on top of `engram export`.
type Source struct {
	bin string
	env []string
	run Runner
}

// New returns a Source for o.
func New(o Options) *Source {
	s := &Source{bin: o.Bin, env: o.Env, run: o.Run}
	if s.bin == "" {
		s.bin = "engram"
	}
	if s.run == nil {
		s.run = execRun
	}
	return s
}

func execRun(ctx context.Context, bin string, args, env []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), env...)
	// A killed shell wrapper can leave grandchildren holding the output pipe.
	cmd.WaitDelay = 2 * time.Second
	return cmd.CombinedOutput()
}

// Snapshot exports project (every project when empty) into a private
// temporary directory, parses the JSON and removes the directory before
// returning, on every path, because the export holds private memories.
//
// The snapshot holds every observation as a memory and every relation between
// observations as a link, settled or not.
func (s *Source) Snapshot(ctx context.Context, project string) (ingest.Snapshot, error) {
	var none ingest.Snapshot
	dir, err := os.MkdirTemp("", "mneme-engram-export-")
	if err != nil {
		return none, fmt.Errorf("engram: create temporary directory: %w", err)
	}
	defer os.RemoveAll(dir)

	file := filepath.Join(dir, "export.json")
	args := []string{"export", file}
	if project != "" {
		args = append(args, "--project", project)
	} else {
		args = append(args, "--all")
	}

	out, err := s.run(ctx, s.bin, args, s.env)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return none, fmt.Errorf("engram: export cancelled: %w", errors.Join(ctxErr, err))
		}
		// engram prints "engram: unknown project: <name>" and exits non-zero
		// for a project it has never stored anything for. That project simply
		// has no memories, so it is an empty snapshot. This matches engram's
		// message text (v3.7.x); there is no distinct exit code to rely on.
		if bytes.Contains(out, []byte("unknown project")) {
			return none, nil
		}
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			return none, ingest.Unavailable(fmt.Errorf("engram: executable %q not found: %w", s.bin, err))
		}
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return none, fmt.Errorf("engram: export failed: %w: %s", err, msg)
		}
		return none, fmt.Errorf("engram: export failed: %w", err)
	}

	f, err := os.Open(file)
	if err != nil {
		return none, fmt.Errorf("engram: export file was not written: %w", err)
	}
	defer f.Close()
	return parse(f)
}

type rawObservation struct {
	ID           int64   `json:"id"`
	SyncID       string  `json:"sync_id"`
	SessionID    string  `json:"session_id"`
	Type         string  `json:"type"`
	Title        string  `json:"title"`
	Content      string  `json:"content"`
	Project      *string `json:"project"`
	CreatedAt    string  `json:"created_at"`
	UpdatedAt    string  `json:"updated_at"`
	DeletedAt    *string `json:"deleted_at"`
	SupersededBy string  `json:"superseded_by_sync_id"`
}

type rawSession struct {
	ID      string `json:"id"`
	Project string `json:"project"`
}

// rawRelation is a relation between two observations, named by their sync
// ids. In a supersedes relation the source is the newer observation.
type rawRelation struct {
	SyncID     string  `json:"sync_id"`
	Relation   string  `json:"relation"`
	Status     string  `json:"judgment_status"`
	SourceID   string  `json:"source_id"`
	TargetID   string  `json:"target_id"`
	Confidence float64 `json:"confidence"`
	Reason     string  `json:"reason"`
	CreatedAt  string  `json:"created_at"`
	UpdatedAt  string  `json:"updated_at"`
}

// parse streams the export so large files are never held as one string. Keys
// may arrive in any order, so project resolution happens after the scan.
func parse(r io.Reader) (ingest.Snapshot, error) {
	var none ingest.Snapshot
	dec := json.NewDecoder(r)
	if err := expectDelim(dec, '{'); err != nil {
		return none, invalid(err)
	}
	sessions := map[string]string{}
	var obs []rawObservation
	var links []ingest.Link
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return none, invalid(err)
		}
		key, _ := tok.(string)
		switch key {
		case "sessions":
			err = decodeArray(dec, func(s rawSession) { sessions[s.ID] = s.Project })
		case "observations":
			err = decodeArray(dec, func(o rawObservation) { obs = append(obs, o) })
		case "relations":
			err = decodeArray(dec, func(r rawRelation) { links = append(links, toLink(r)) })
		default:
			var skip json.RawMessage
			err = dec.Decode(&skip)
		}
		if err != nil {
			return none, invalid(err)
		}
	}
	if err := expectDelim(dec, '}'); err != nil {
		return none, invalid(err)
	}

	mems := make([]ingest.Memory, 0, len(obs))
	for _, o := range obs {
		mems = append(mems, toMemory(o, sessions))
	}
	return ingest.Snapshot{Memories: mems, Links: links}, nil
}

func invalid(err error) error {
	return fmt.Errorf("engram: export file is invalid JSON: %w", err)
}

func expectDelim(dec *json.Decoder, want json.Delim) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != want {
		return fmt.Errorf("unexpected token %v, want %q", tok, want)
	}
	return nil
}

// decodeArray decodes a JSON array element by element; null is an empty array.
func decodeArray[T any](dec *json.Decoder, each func(T)) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok == nil {
		return nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '[' {
		return fmt.Errorf("unexpected token %v, want array", tok)
	}
	for dec.More() {
		var v T
		if err := dec.Decode(&v); err != nil {
			return err
		}
		each(v)
	}
	return expectDelim(dec, ']')
}

func toMemory(o rawObservation, sessions map[string]string) ingest.Memory {
	id := o.SyncID
	if id == "" {
		id = fmt.Sprintf("local-%d", o.ID)
	}
	project := ""
	if o.Project != nil {
		project = *o.Project
	}
	if project == "" {
		project = sessions[o.SessionID]
	}
	updated := parseTime(o.UpdatedAt)
	if updated.IsZero() {
		updated = parseTime(o.CreatedAt)
	}
	return ingest.Memory{
		ID:           id,
		Ref:          o.ID,
		Project:      project,
		Type:         o.Type,
		Title:        o.Title,
		Content:      o.Content,
		UpdatedAt:    updated,
		Deleted:      o.DeletedAt != nil && *o.DeletedAt != "",
		SupersededBy: o.SupersededBy,
	}
}

// toLink maps a relation as engram stores it. Nothing is filtered here: which
// links the graph keeps is the ingestion's decision. The ends are sync ids,
// which are the IDs of the memories they name.
func toLink(r rawRelation) ingest.Link {
	updated := parseTime(r.UpdatedAt)
	if updated.IsZero() {
		updated = parseTime(r.CreatedAt)
	}
	return ingest.Link{
		ID:         r.SyncID,
		Kind:       r.Relation,
		Status:     r.Status,
		Source:     r.SourceID,
		Target:     r.TargetID,
		Confidence: r.Confidence,
		Reason:     r.Reason,
		UpdatedAt:  updated,
	}
}

// parseTime reads engram timestamps as UTC. Go accepts fractional seconds when
// parsing even if the layout has none. An unparsable value gives the zero time.
func parseTime(s string) time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
