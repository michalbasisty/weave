package server

import (
	"encoding/json"
	"net/http"

	"github.com/michalbasisty/weave/internal/weave"
)

// learningRoutes serve the Learnings view: every learning in .weave/learnings,
// and the two things a person does with a seeded draft, accept it or drop it.
// Writes need the page's token; only a draft can be dropped from the page, so an
// accepted learning is removed in git, where the team sees it go.
func (c Config) learningRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/learnings", func(w http.ResponseWriter, r *http.Request) {
		all, err := weave.ReadLearnings(c.Root)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"learnings": all, "dir": weave.LearningsDir})
	})
	write := func(path string, do func(name string) (string, error)) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				writeJSON(w, 405, map[string]string{"error": "POST"})
				return
			}
			if !c.authed(r) {
				writeJSON(w, 403, map[string]string{"error": "missing token"})
				return
			}
			var body struct {
				Name string `json:"name"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Name == "" {
				writeJSON(w, 400, map[string]string{"error": "name is required"})
				return
			}
			msg, err := do(body.Name)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "output": msg})
		})
	}
	write("/api/learning-accept", func(name string) (string, error) {
		changed, err := weave.AcceptLearning(c.Root, name)
		if err != nil {
			return "", err
		}
		if !changed {
			return name + " was not a draft", nil
		}
		return "accepted " + name, nil
	})
	write("/api/learning-drop", func(name string) (string, error) {
		all, err := weave.ReadLearnings(c.Root)
		if err != nil {
			return "", err
		}
		for _, l := range all {
			if l.Name == name {
				if !l.Draft {
					return "", errDraftOnly
				}
				return "dropped " + name, weave.RemoveLearning(c.Root, name)
			}
		}
		return "", errNoLearning
	})
}

type serverErr string

func (e serverErr) Error() string { return string(e) }

const (
	errDraftOnly  serverErr = "only a draft can be dropped here; remove an accepted learning in git"
	errNoLearning serverErr = "no such learning"
)
