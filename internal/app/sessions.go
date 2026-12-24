package app

import (
	"fmt"
	"strings"

	"github.com/sk3y04/tansu/engine"
	"github.com/sk3y04/tansu/internal/config"
	"github.com/sk3y04/tansu/internal/session"
)

// SessionDTO maps the durable session store onto the API contract.
type SessionDTO struct {
	Name      string            `json:"name"`
	CreatedAt string            `json:"createdAt,omitempty"`
	UpdatedAt string            `json:"updatedAt,omitempty"`
	Entries   []SessionEntryDTO `json:"entries"`
}

// SessionEntryDTO is one URL entry in a session.
type SessionEntryDTO struct {
	URL       string `json:"url"`
	Status    string `json:"status"`
	Attempts  int    `json:"attempts,omitempty"`
	LastError string `json:"lastError,omitempty"`
}

// SessionListDTO is the session list response.
type SessionListDTO struct {
	Sessions []SessionDTO `json:"sessions"`
}

// ToSessionDTO converts a session store object to its wire DTO.
func ToSessionDTO(s *session.Session) SessionDTO {
	dto := SessionDTO{Name: s.Name}
	if !s.CreatedAt.IsZero() {
		dto.CreatedAt = formatTimeUTC(s.CreatedAt)
	}
	if !s.UpdatedAt.IsZero() {
		dto.UpdatedAt = formatTimeUTC(s.UpdatedAt)
	}
	entries := s.EntriesByStatus(
		session.StatusPending, session.StatusRunning, session.StatusSucceeded,
		session.StatusFailed, session.StatusSkipped,
	)
	dto.Entries = make([]SessionEntryDTO, 0, len(entries))
	for _, e := range entries {
		dto.Entries = append(dto.Entries, SessionEntryDTO{
			URL:       e.URL,
			Status:    string(e.Status),
			Attempts:  e.Attempts,
			LastError: e.LastError,
		})
	}
	return dto
}

// ListSessions lists durable sessions.
func (s *Service) ListSessions() (SessionListDTO, error) {
	infos, err := session.List()
	if err != nil {
		return SessionListDTO{}, fmt.Errorf("list sessions: %w", err)
	}
	out := SessionListDTO{Sessions: []SessionDTO{}}
	for _, info := range infos {
		sess, err := session.Load(info.Name)
		if err != nil {
			out.Sessions = append(out.Sessions, SessionDTO{Name: info.Name})
			continue
		}
		out.Sessions = append(out.Sessions, ToSessionDTO(sess))
	}
	return out, nil
}

// GetSession returns one durable session.
func (s *Service) GetSession(name string) (SessionDTO, error) {
	sess, err := session.Load(name)
	if err != nil {
		return SessionDTO{}, NewError("not_found", "no such session")
	}
	return ToSessionDTO(sess), nil
}

// DeleteSession removes a durable session.
func (s *Service) DeleteSession(name string) error {
	if _, err := session.Load(name); err != nil {
		return NewError("not_found", "no such session")
	}
	if err := session.Delete(name); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// PrepareJobSession opens or creates a session, queues the URLs and returns
// the engine config for the job.
func (s *Service) PrepareJobSession(sessName string, urls []string, cfg config.Config) (engine.Config, error) {
	if strings.TrimSpace(sessName) == "" {
		return engine.Config{}, NewError("validation", "session name is required")
	}
	sess, err := session.OpenOrCreate(sessName, cfg)
	if err != nil {
		return engine.Config{}, NewError("validation", "session: "+err.Error())
	}
	if _, err := sess.AddURLs(urls, "web"); err != nil {
		return engine.Config{}, NewError("validation", "queue: "+err.Error())
	}
	return EngineConfigFromSession(cfg), nil
}

// SessionRunPlan returns the URLs, engine config and persisted capture
// options for resuming a session.
type SessionRunPlan struct {
	Session string
	URLs    []string
	Engine  engine.Config
	Options config.Config
}

// JobSession wraps a durable session for the background job runner so the
// transport never reaches into the session store directly.
type JobSession struct {
	sess *session.Session
}

// LoadJobSession loads a session by name for a job.
func (s *Service) LoadJobSession(name string) (*JobSession, error) {
	sess, err := session.Load(name)
	if err != nil {
		return nil, NewError("validation", "session "+name+": "+err.Error())
	}
	return &JobSession{sess: sess}, nil
}

// Start marks a URL as running.
func (j *JobSession) Start(rawURL string) { j.sess.Start(rawURL) }

// Success marks a URL as succeeded.
func (j *JobSession) Success(rawURL string) { j.sess.Success(rawURL) }

// Failure marks a URL as failed with err's message.
func (j *JobSession) Failure(rawURL string, err error) { j.sess.Failure(rawURL, err) }

// PlanSessionRun validates a resume/retry-failed request.
func (s *Service) PlanSessionRun(name string, failedOnly bool) (SessionRunPlan, error) {
	sess, err := session.Load(name)
	if err != nil {
		return SessionRunPlan{}, NewError("not_found", "no such session")
	}
	var urls []string
	if failedOnly {
		urls = sess.URLsByStatus(session.StatusFailed)
	} else {
		urls = sess.URLsByStatus(session.StatusPending, session.StatusFailed)
	}
	if len(urls) == 0 {
		what := "pending or failed URLs"
		if failedOnly {
			what = "failed URLs"
		}
		return SessionRunPlan{}, NewError("conflict", "session has no "+what+" to run")
	}
	return SessionRunPlan{Session: sess.Name, URLs: urls, Engine: EngineConfigFromSession(sess.Options), Options: sess.Options}, nil
}

// EngineConfigFromSession maps a persisted session config onto the engine
// facade config.
func EngineConfigFromSession(c config.Config) engine.Config {
	maxItems := 0
	if c.PostLimit > 0 {
		maxItems = c.PostLimit
	}
	return engine.Config{
		WorkDir:            c.OutputDir,
		CookiesFile:        c.CookiesFile,
		CookiesFromBrowser: c.CookiesFromBrowser,
		Quality:            c.Quality,
		AudioOnly:          c.AudioOnly,
		Concurrency:        c.Concurrency,
		SpeedLimit:         c.SpeedLimit,
		MaxItems:           maxItems,
		NoArchive:          c.NoArchive,
		OutputLayout:       c.OutputLayout,
		ChromePath:         c.ChromePath,
		ProxyURL:           c.ProxyURL,
		WriteSubs:          c.WriteSubs,
		SubLangs:           c.SubLangs,
		RetryAttempts:      c.RetryAttempts,
		AutoInstall:        false,
		IsolatedWorkspace:  true,
		DisableHistory:     true,
	}
}
