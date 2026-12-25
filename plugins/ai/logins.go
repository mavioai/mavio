// Logins relayed to an administrator: a provider's login flow runs in the
// plugin while the server follows it for the links, codes and prompts to
// show and answers its prompts.

package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
)

// loginState is a login's state.
type loginState string

const (
	loginRunning   loginState = "running"
	loginSucceeded loginState = "succeeded"
	loginFailed    loginState = "failed"
	loginCanceled  loginState = "canceled"
)

// pendingPrompt is a prompt a login waits for an answer to.
type pendingPrompt struct {
	id     string
	prompt ai.AuthPrompt
}

// loginView is what a login has shown so far.
type loginView struct {
	state  loginState
	events []ai.AuthEvent
	prompt *pendingPrompt
	errMsg string
}

type activePrompt struct {
	id     string
	prompt ai.AuthPrompt
	answer chan string
	cancel chan error
	once   sync.Once
}

func (p *activePrompt) resolve(value string) {
	p.once.Do(func() {
		p.answer <- value
	})
}

func (p *activePrompt) reject(err error) {
	p.once.Do(func() {
		p.cancel <- err
	})
}

type loginEntry struct {
	state   loginState
	events  []ai.AuthEvent
	prompt  *activePrompt
	errMsg  string
	ctx     context.Context
	cancel  context.CancelFunc
	ended   time.Time
	done    chan struct{}
	waiters map[chan struct{}]struct{}
}

func (l *loginEntry) notifyLocked() {
	for ch := range l.waiters {
		close(ch)
		delete(l.waiters, ch)
	}
}

func (l *loginEntry) viewLocked() loginView {
	v := loginView{
		state:  l.state,
		events: slices.Clone(l.events),
		errMsg: l.errMsg,
	}
	if l.prompt != nil {
		v.prompt = &pendingPrompt{id: l.prompt.id, prompt: l.prompt.prompt}
	}
	return v
}

const (
	loginKeep      = 10 * time.Minute
	maxLoginEvents = 100
)

// logins runs the login flows the server starts.
type logins struct {
	models  *ai.Models
	options ai.LoginOptions
	now     func() time.Time

	mu      sync.Mutex
	entries map[string]*loginEntry
}

func newLogins(models *ai.Models, options ai.LoginOptions, now func() time.Time) *logins {
	if now == nil {
		now = time.Now
	}
	return &logins{
		models:  models,
		options: options,
		now:     now,
		entries: make(map[string]*loginEntry),
	}
}

// start starts logging in to a provider with authType and returns the login's ID.
// One login runs at a time: a new one cancels those still running, which an
// administrator who left them can no longer finish, and starts once they have
// ended, since flows such as ChatGPT's listen on a fixed local port.
func (ls *logins) start(providerID string, authType ai.AuthType) string {
	ls.mu.Lock()
	ls.expireLocked()
	var running []*loginEntry
	for _, l := range ls.entries {
		if l.state == loginRunning {
			running = append(running, l)
			ls.cancelLocked(l)
		}
	}
	id := newUUID()
	ctx, cancel := context.WithCancel(context.Background())
	entry := &loginEntry{
		state:   loginRunning,
		ctx:     ctx,
		cancel:  cancel,
		done:    make(chan struct{}),
		waiters: make(map[chan struct{}]struct{}),
	}
	ls.entries[id] = entry
	ls.mu.Unlock()

	interaction := ai.AuthInteraction{
		Prompt: func(pctx context.Context, prompt ai.AuthPrompt) (string, error) {
			if pctx.Err() != nil {
				return "", errors.New("prompt canceled")
			}
			if entry.ctx.Err() != nil {
				return "", errors.New("login canceled")
			}
			pending := &activePrompt{
				id:     newUUID(),
				prompt: prompt,
				answer: make(chan string, 1),
				cancel: make(chan error, 1),
			}
			ls.mu.Lock()
			if entry.ctx.Err() != nil || entry.state != loginRunning {
				ls.mu.Unlock()
				return "", errors.New("login canceled")
			}
			entry.prompt = pending
			entry.notifyLocked()
			ls.mu.Unlock()

			clearPending := func() {
				ls.mu.Lock()
				if entry.prompt == pending {
					entry.prompt = nil
					entry.notifyLocked()
				}
				ls.mu.Unlock()
			}
			defer clearPending()

			select {
			case value := <-pending.answer:
				return value, nil
			case err := <-pending.cancel:
				return "", err
			case <-pctx.Done():
				return "", errors.New("prompt canceled")
			case <-entry.ctx.Done():
				return "", errors.New("login canceled")
			}
		},
		Notify: func(event ai.AuthEvent) {
			ls.mu.Lock()
			entry.events = append(entry.events, event)
			if len(entry.events) > maxLoginEvents {
				entry.events = entry.events[len(entry.events)-maxLoginEvents:]
			}
			entry.notifyLocked()
			ls.mu.Unlock()
		},
	}

	go func() {
		defer close(entry.done)
		for _, prev := range running {
			<-prev.done
		}
		if entry.ctx.Err() != nil {
			ls.end(entry, loginCanceled, "")
			return
		}
		_, err := ls.models.Login(entry.ctx, providerID, authType, interaction, ls.options)
		if err == nil {
			ls.end(entry, loginSucceeded, "")
			return
		}
		if entry.ctx.Err() != nil {
			ls.end(entry, loginCanceled, "")
			return
		}
		ls.end(entry, loginFailed, err.Error())
	}()

	return id
}

func (ls *logins) get(id string) (loginView, bool) {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	ls.expireLocked()
	entry, ok := ls.entries[id]
	if !ok {
		return loginView{}, false
	}
	return entry.viewLocked(), true
}

// watch calls emit with the login's current view, then again each time it
// changes, until the login ends or ctx is canceled. Returns false if the
// login does not exist.
func (ls *logins) watch(ctx context.Context, id string, emit func(loginView) error) (bool, error) {
	ls.mu.Lock()
	ls.expireLocked()
	entry, ok := ls.entries[id]
	if !ok {
		ls.mu.Unlock()
		return false, nil
	}
	for {
		ch := make(chan struct{})
		entry.waiters[ch] = struct{}{}
		v := entry.viewLocked()
		ls.mu.Unlock()

		if err := emit(v); err != nil {
			ls.mu.Lock()
			delete(entry.waiters, ch)
			ls.mu.Unlock()
			return true, err
		}
		if v.state != loginRunning {
			ls.mu.Lock()
			delete(entry.waiters, ch)
			ls.mu.Unlock()
			return true, nil
		}

		select {
		case <-ch:
		case <-ctx.Done():
			ls.mu.Lock()
			delete(entry.waiters, ch)
			ls.mu.Unlock()
			return true, nil
		}
		ls.mu.Lock()
	}
}

func (ls *logins) answer(id, promptID, value string) bool {
	ls.mu.Lock()
	entry, ok := ls.entries[id]
	var prompt *activePrompt
	if ok && entry.prompt != nil && entry.prompt.id == promptID {
		prompt = entry.prompt
	}
	ls.mu.Unlock()
	if prompt == nil {
		return false
	}
	prompt.resolve(value)
	return true
}

func (ls *logins) cancel(id string) bool {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	entry, ok := ls.entries[id]
	if !ok {
		return false
	}
	ls.cancelLocked(entry)
	return true
}

func (ls *logins) cancelLocked(entry *loginEntry) {
	if entry.state != loginRunning {
		return
	}
	entry.cancel()
	if entry.prompt != nil {
		entry.prompt.reject(errors.New("login canceled"))
	}
}

func (ls *logins) close() {
	ls.mu.Lock()
	var wait []*loginEntry
	for _, entry := range ls.entries {
		ls.cancelLocked(entry)
		wait = append(wait, entry)
	}
	ls.mu.Unlock()
	for _, entry := range wait {
		<-entry.done
	}
}

func (ls *logins) end(entry *loginEntry, state loginState, errMsg string) {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	entry.state = state
	entry.prompt = nil
	if state == loginFailed {
		entry.errMsg = errMsg
	}
	entry.ended = ls.now()
	entry.notifyLocked()
}

func (ls *logins) expireLocked() {
	now := ls.now()
	for id, entry := range ls.entries {
		if !entry.ended.IsZero() && now.Sub(entry.ended) > loginKeep {
			delete(ls.entries, id)
		}
	}
}
