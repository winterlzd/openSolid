package mcp

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

type sseEvent struct {
	Event string
	Data  []byte
}

type sseStream struct {
	id     uint64
	events chan sseEvent
	done   chan struct{}
}

type session struct {
	id              string
	protocolVersion string
	profile         string
	createdAt       time.Time
	initialized     bool

	mu      sync.Mutex
	closed  bool
	done    chan struct{}
	streams map[uint64]*sseStream
}

func newSession(id, protocolVersion string) *session {
	return &session{
		id:              id,
		protocolVersion: protocolVersion,
		createdAt:       time.Now(),
		done:            make(chan struct{}),
		streams:         make(map[uint64]*sseStream),
	}
}

func (s *session) addStream(streamID uint64) (*sseStream, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, false
	}
	st := &sseStream{
		id:     streamID,
		events: make(chan sseEvent, 32),
		done:   make(chan struct{}),
	}
	s.streams[streamID] = st
	return st, true
}

func (s *session) removeStream(streamID uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.streams[streamID]; ok {
		delete(s.streams, streamID)
		close(st.done)
	}
}

func (s *session) send(ev sseEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	for _, st := range s.streams {
		select {
		case st.events <- ev:
		default:
			// Drop if slow consumer buffer is full so notifications never deadlock.
		}
	}
}

func (s *session) markInitialized() {
	s.mu.Lock()
	s.initialized = true
	s.mu.Unlock()
}

func (s *session) getProtocolVersion() string {
	s.mu.Lock()
	v := s.protocolVersion
	s.mu.Unlock()
	return v
}

func (s *session) setProtocolVersion(v string) {
	s.mu.Lock()
	s.protocolVersion = v
	s.mu.Unlock()
}

func (s *session) getProfile() string {
	s.mu.Lock()
	p := s.profile
	s.mu.Unlock()
	return p
}

func (s *session) setProfile(p string) {
	s.mu.Lock()
	s.profile = p
	s.mu.Unlock()
}

func (s *session) close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	close(s.done)
	for id, st := range s.streams {
		delete(s.streams, id)
		close(st.done)
	}
	s.mu.Unlock()
}

type sessionManager struct {
	mu          sync.RWMutex
	sessions    map[string]*session
	orphanStreams map[uint64]*sseStream
	nextStream  uint64
}

func newSessionManager() *sessionManager {
	return &sessionManager{
		sessions:      make(map[string]*session),
		orphanStreams: make(map[uint64]*sseStream),
	}
}

func generateSessionID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func (m *sessionManager) create(protocolVersion string) (*session, error) {
	id, err := generateSessionID()
	if err != nil {
		return nil, err
	}
	sess := newSession(id, protocolVersion)
	m.mu.Lock()
	m.sessions[id] = sess
	m.mu.Unlock()
	return sess, nil
}

func (m *sessionManager) get(id string) (*session, bool) {
	m.mu.RLock()
	sess, ok := m.sessions[id]
	m.mu.RUnlock()
	return sess, ok
}

func (m *sessionManager) delete(id string) bool {
	m.mu.Lock()
	sess, ok := m.sessions[id]
	if ok {
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	if ok {
		sess.close()
	}
	return ok
}

func (m *sessionManager) count() int {
	m.mu.RLock()
	n := len(m.sessions)
	m.mu.RUnlock()
	return n
}

func (m *sessionManager) nextStreamID() uint64 {
	m.mu.Lock()
	m.nextStream++
	id := m.nextStream
	m.mu.Unlock()
	return id
}

func (m *sessionManager) addOrphanStream() *sseStream {
	m.mu.Lock()
	m.nextStream++
	id := m.nextStream
	st := &sseStream{
		id:     id,
		events: make(chan sseEvent, 32),
		done:   make(chan struct{}),
	}
	m.orphanStreams[id] = st
	m.mu.Unlock()
	return st
}

func (m *sessionManager) removeOrphanStream(id uint64) {
	m.mu.Lock()
	if st, ok := m.orphanStreams[id]; ok {
		delete(m.orphanStreams, id)
		close(st.done)
	}
	m.mu.Unlock()
}

func (m *sessionManager) broadcast(ev sseEvent) {
	m.mu.RLock()
	sessions := make([]*session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	orphans := make([]*sseStream, 0, len(m.orphanStreams))
	for _, st := range m.orphanStreams {
		orphans = append(orphans, st)
	}
	m.mu.RUnlock()

	for _, s := range sessions {
		s.send(ev)
	}
	for _, st := range orphans {
		select {
		case st.events <- ev:
		default:
		}
	}
}

func (m *sessionManager) closeAll() {
	m.mu.Lock()
	sessions := make([]*session, 0, len(m.sessions))
	for id, s := range m.sessions {
		sessions = append(sessions, s)
		delete(m.sessions, id)
	}
	orphans := make([]*sseStream, 0, len(m.orphanStreams))
	for id, st := range m.orphanStreams {
		orphans = append(orphans, st)
		delete(m.orphanStreams, id)
	}
	m.mu.Unlock()

	for _, s := range sessions {
		s.close()
	}
	for _, st := range orphans {
		close(st.done)
	}
}
