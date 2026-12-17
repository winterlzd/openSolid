package exchange

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const (
	oswMagic       uint32 = 0x3157534F // "OSW1" little-endian
	oswHeaderBytes        = 36
	oswMaxPayload         = 224 << 20

	oswCmdOpenSession    uint32 = 0x01
	oswCmdCloseSession   uint32 = 0x02
	oswCmdSetBaseBRep    uint32 = 0x03
	oswCmdEvalHistory    uint32 = 0x04
	oswCmdCancelRevision uint32 = 0x05
	oswCmdExportSession  uint32 = 0x06
	oswCmdShutdown       uint32 = 0x07

	oswRespAck          uint32 = 0x81
	oswRespEvalResult   uint32 = 0x84
	oswRespExportResult uint32 = 0x86
	oswRespError        uint32 = 0xFF
)

// EvalHistory request flags.
const (
	EvalFlagMesh         uint32 = 1 << 0
	EvalFlagHistoryDelta uint32 = 1 << 1
	EvalFlagMass         uint32 = 1 << 2
)

// EvalHistory response status codes.
const (
	EvalStatusOK        uint32 = 0
	EvalStatusError     uint32 = 1
	EvalStatusCancelled uint32 = 2
)

var (
	// ErrRevisionCancelled indicates an EvalHistory call was superseded by a newer revision or CancelRevision.
	ErrRevisionCancelled = errors.New("OCCT 会话评估已被更新版本取消")
	// ErrSessionClosed indicates the SessionManager or session handle has already been closed.
	ErrSessionClosed = errors.New("OCCT 会话已关闭")

	errWorkerDisconnected = errors.New("OCCT 常驻进程连接已断开")
)

type oswFrame struct {
	Type        uint32
	ReqID       uint64
	SessionID   uint64
	DocRevision uint64
	Payload     []byte
}

func writeOSWFrame(w io.Writer, f oswFrame) error {
	if len(f.Payload) > oswMaxPayload {
		return fmt.Errorf("OSW1 frame payload %d exceeds limit %d", len(f.Payload), oswMaxPayload)
	}
	var hdr [oswHeaderBytes]byte
	le := binary.LittleEndian
	le.PutUint32(hdr[0:4], oswMagic)
	le.PutUint32(hdr[4:8], f.Type)
	le.PutUint64(hdr[8:16], f.ReqID)
	le.PutUint64(hdr[16:24], f.SessionID)
	le.PutUint64(hdr[24:32], f.DocRevision)
	le.PutUint32(hdr[32:36], uint32(len(f.Payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(f.Payload) > 0 {
		if _, err := w.Write(f.Payload); err != nil {
			return err
		}
	}
	return nil
}

func readOSWFrame(r io.Reader) (oswFrame, error) {
	var hdr [oswHeaderBytes]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return oswFrame{}, err
	}
	le := binary.LittleEndian
	magic := le.Uint32(hdr[0:4])
	if magic != oswMagic {
		return oswFrame{}, fmt.Errorf("invalid OSW1 magic 0x%08x", magic)
	}
	payloadLen := le.Uint32(hdr[32:36])
	if payloadLen > oswMaxPayload {
		return oswFrame{}, fmt.Errorf("OSW1 payload length %d exceeds limit %d", payloadLen, oswMaxPayload)
	}
	var payload []byte
	if payloadLen > 0 {
		payload = make([]byte, payloadLen)
		if _, err := io.ReadFull(r, payload); err != nil {
			return oswFrame{}, err
		}
	}
	return oswFrame{
		Type:        le.Uint32(hdr[4:8]),
		ReqID:       le.Uint64(hdr[8:16]),
		SessionID:   le.Uint64(hdr[16:24]),
		DocRevision: le.Uint64(hdr[24:32]),
		Payload:     payload,
	}, nil
}

// SessionInfo describes an opened OCCT geometry session.
type SessionInfo struct {
	SessionID     uint64
	KernelVersion string
	Capabilities  uint32
	Deflection    float64
	Fallback      bool
}

// SessionStepSupportRef carries an optional face support reference for a feature step.
type SessionStepSupportRef struct {
	Face *cad.FaceRef
}

// SessionEvalOptions configures one EvalHistory call on a session.
type SessionEvalOptions struct {
	Plan        *cad.ExactPlan
	Suppressed  []bool
	SupportRefs []SessionStepSupportRef
	Flags       uint32
	Density     float64
}

// SessionStepStatus reports per-feature execution status returned by the persistent worker.
type SessionStepStatus struct {
	FeatureUUID [16]byte
	Status      uint32
	Message     string
}

// EvalSessionResult holds the decoded output of EvalHistory.
type EvalSessionResult struct {
	Revision     uint64
	Status       uint32
	FailedIndex  int32
	Error        string
	StepStatuses []SessionStepStatus
	Model        *cad.ExactMetrics
	Mass         *cad.ExactMass
	Delta        *cad.TopoHistoryDelta
	OSBM         *OSBMDocument
	Fallback     bool
}

// SessionManagerOption configures SessionManager creation.
type SessionManagerOption func(*sessionManagerConfig)

type sessionManagerConfig struct {
	workerPath        string
	workerArgs        []string
	allowFallback     bool
	maxRestarts       int
	defaultDeflection float64
	handshakeTimeout  time.Duration
}

// WithWorkerPath overrides the opensolid-occt binary path (primarily for tests).
func WithWorkerPath(path string) SessionManagerOption {
	return func(c *sessionManagerConfig) { c.workerPath = path }
}

// WithWorkerArgs sets the CLI arguments passed before "--session" when launching the worker.
func WithWorkerArgs(args ...string) SessionManagerOption {
	return func(c *sessionManagerConfig) { c.workerArgs = append([]string(nil), args...) }
}

// WithFallbackSingleShot controls whether SessionManager falls back to single-shot
// opensolid-occt when the staged binary does not support "--session". Default: true.
func WithFallbackSingleShot(allow bool) SessionManagerOption {
	return func(c *sessionManagerConfig) { c.allowFallback = allow }
}

// WithMaxRestarts sets the maximum automatic restarts after worker crashes for a single call.
func WithMaxRestarts(n int) SessionManagerOption {
	return func(c *sessionManagerConfig) { c.maxRestarts = n }
}

// WithDeflection sets the default tessellation deflection used when OpenSession receives <= 0.
func WithDeflection(d float64) SessionManagerOption {
	return func(c *sessionManagerConfig) { c.defaultDeflection = d }
}

type sessionRecord struct {
	id                uint64
	deflection        float64
	baseBRep          []byte
	baseSHA           [32]byte
	minActiveRevision uint64
	lastRevision      uint64
	lastPlan          *cad.ExactPlan
	lastDensity       float64

	inflightMu sync.Mutex
	inflight   map[uint64]context.CancelFunc // reqID -> cancel for revision cancellation
}

// SessionManager manages persistent OCCT "--session" worker processes with
// automatic crash recovery and transparent fallback to single-shot evaluation.
type SessionManager struct {
	cfg sessionManagerConfig

	nextSessionID atomic.Uint64
	nextReqID     atomic.Uint64

	mu           sync.Mutex
	closed       bool
	fallbackMode bool
	restarts     int
	worker       *oswWorkerProcess
	sessions     map[uint64]*sessionRecord
}

// NewSessionManager creates a SessionManager using default or supplied options.
func NewSessionManager(opts ...SessionManagerOption) *SessionManager {
	cfg := sessionManagerConfig{
		allowFallback:     true,
		maxRestarts:       2,
		defaultDeflection: 0.025,
		handshakeTimeout:  5 * time.Second,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return &SessionManager{
		cfg:      cfg,
		sessions: make(map[uint64]*sessionRecord),
	}
}

// RestartCount returns how many times the persistent worker process was restarted.
func (m *SessionManager) RestartCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.restarts
}

// IsFallback reports whether SessionManager fell back to single-shot mode.
func (m *SessionManager) IsFallback() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.fallbackMode
}

// OpenSession starts a new persistent geometry session (or single-shot fallback session).
func (m *SessionManager) OpenSession(ctx context.Context, deflection float64) (*SessionInfo, error) {
	if deflection <= 0 || !isFiniteFloat64(deflection) {
		deflection = m.cfg.defaultDeflection
	}
	sid := m.nextSessionID.Add(1)
	rec := &sessionRecord{
		id:         sid,
		deflection: deflection,
		inflight:   make(map[uint64]context.CancelFunc),
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrSessionClosed
	}
	m.sessions[sid] = rec
	useFallback := m.fallbackMode
	m.mu.Unlock()

	if useFallback {
		return &SessionInfo{
			SessionID:     sid,
			KernelVersion: "OCCT 7.9.3",
			Deflection:    deflection,
			Fallback:      true,
		}, nil
	}

	info, err := m.openOnWorker(ctx, rec)
	if err == nil {
		return info, nil
	}

	m.mu.Lock()
	delete(m.sessions, sid)
	m.mu.Unlock()
	return nil, err
}

func (m *SessionManager) openOnWorker(ctx context.Context, rec *sessionRecord) (*SessionInfo, error) {
	w, err := m.ensureWorker(ctx)
	if err != nil {
		if m.cfg.allowFallback && isSessionModeUnsupported(err) {
			return m.enableFallbackSession(rec)
		}
		return nil, err
	}

	var payload [8]byte
	binary.LittleEndian.PutUint64(payload[:], math.Float64bits(rec.deflection))

	hctx := ctx
	if m.cfg.handshakeTimeout > 0 {
		var cancel context.CancelFunc
		hctx, cancel = context.WithTimeout(ctx, m.cfg.handshakeTimeout)
		defer cancel()
	}

	resp, err := w.call(hctx, oswFrame{
		Type:      oswCmdOpenSession,
		ReqID:     m.nextReqID.Add(1),
		SessionID: rec.id,
		Payload:   payload[:],
	})
	if err != nil {
		if m.cfg.allowFallback && (errors.Is(err, errWorkerDisconnected) || isSessionModeUnsupported(err)) {
			m.discardWorker(w)
			return m.enableFallbackSession(rec)
		}
		return nil, err
	}
	caps, ver, err := decodeOpenSessionAck(resp.Payload)
	if err != nil {
		return nil, err
	}
	return &SessionInfo{
		SessionID:     rec.id,
		KernelVersion: ver,
		Capabilities:  caps,
		Deflection:    rec.deflection,
	}, nil
}

func (m *SessionManager) enableFallbackSession(rec *sessionRecord) (*SessionInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrSessionClosed
	}
	m.fallbackMode = true
	return &SessionInfo{
		SessionID:     rec.id,
		KernelVersion: "OCCT 7.9.3",
		Deflection:    rec.deflection,
		Fallback:      true,
	}, nil
}

// CloseSession closes an active session and releases any server-side cached B-Rep state.
func (m *SessionManager) CloseSession(ctx context.Context, sessionID uint64) error {
	m.mu.Lock()
	rec, ok := m.sessions[sessionID]
	if ok {
		delete(m.sessions, sessionID)
	}
	w := m.worker
	fallback := m.fallbackMode
	m.mu.Unlock()

	if !ok {
		return nil
	}
	rec.cancelAllInflight()

	if fallback || w == nil || !w.alive() {
		return nil
	}
	_, err := w.call(ctx, oswFrame{
		Type:      oswCmdCloseSession,
		ReqID:     m.nextReqID.Add(1),
		SessionID: sessionID,
	})
	if errors.Is(err, errWorkerDisconnected) {
		return nil
	}
	return err
}

// SetBaseBRep binds an imported B-Rep base shape to the session and caches it
// for automatic crash recovery.
func (m *SessionManager) SetBaseBRep(ctx context.Context, sessionID uint64, brep []byte) error {
	rec, fallback, err := m.lookupSession(sessionID)
	if err != nil {
		return err
	}
	if len(brep) > 128<<20 {
		return fmt.Errorf("基础 B-Rep 超过 128 MiB 限制")
	}

	cp := append([]byte(nil), brep...)
	sha := sha256.Sum256(cp)

	m.mu.Lock()
	rec.baseBRep = cp
	rec.baseSHA = sha
	m.mu.Unlock()

	if fallback {
		return nil
	}
	return m.withRestartRetry(ctx, func(w *oswWorkerProcess) error {
		return m.sendSetBaseBRep(ctx, w, sessionID, sha, cp)
	})
}

func (m *SessionManager) sendSetBaseBRep(ctx context.Context, w *oswWorkerProcess, sessionID uint64, sha [32]byte, brep []byte) error {
	var buf bytes.Buffer
	buf.Grow(36 + len(brep))
	buf.Write(sha[:])
	writeU32(&buf, uint32(len(brep)))
	buf.Write(brep)
	_, err := w.call(ctx, oswFrame{
		Type:      oswCmdSetBaseBRep,
		ReqID:     m.nextReqID.Add(1),
		SessionID: sessionID,
		Payload:   buf.Bytes(),
	})
	return err
}

// EvalHistory evaluates an exact feature history at docRevision, returning exact
// metrics, mass properties, TopoHistoryDelta, and/or OSBM tessellation.
func (m *SessionManager) EvalHistory(ctx context.Context, sessionID uint64, docRevision uint64, opts SessionEvalOptions) (*EvalSessionResult, error) {
	if opts.Plan == nil {
		return nil, fmt.Errorf("缺少精确特征历史")
	}
	if opts.Density < 0 || !isFiniteFloat64(opts.Density) {
		return nil, fmt.Errorf("密度必须是有限正数，0 使用默认值")
	}
	rec, fallback, err := m.lookupSession(sessionID)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	if docRevision < rec.minActiveRevision {
		m.mu.Unlock()
		return &EvalSessionResult{Revision: docRevision, Status: EvalStatusCancelled, Error: ErrRevisionCancelled.Error(), Fallback: fallback}, ErrRevisionCancelled
	}
	plan := cloneExactPlan(opts.Plan)
	if len(plan.BRep) == 0 && len(rec.baseBRep) > 0 {
		plan.BRep = append([]byte(nil), rec.baseBRep...)
	}
	rec.lastPlan = plan
	rec.lastRevision = docRevision
	rec.lastDensity = opts.Density
	m.mu.Unlock()

	if opts.Flags == 0 {
		opts.Flags = EvalFlagMesh | EvalFlagHistoryDelta | EvalFlagMass
	}

	if fallback {
		return m.evalFallback(ctx, rec, docRevision, plan, opts.Density)
	}

	// OSW1 returns a single moments record. Resolve homogeneous materials
	// here. For mixed solids retain the session's mesh and history but
	// integrate the evaluated plan using the OMB1-capable part worker.
	densities, _, err := plan.MassInputs(opts.Density)
	if err != nil {
		return nil, err
	}
	if len(densities) == 1 {
		opts.Density = densities[0]
	}
	payload, err := encodeEvalHistoryPayload(plan, opts)
	if err != nil {
		return nil, err
	}

	reqID := m.nextReqID.Add(1)
	evalCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	rec.registerInflight(reqID, cancel)
	defer rec.unregisterInflight(reqID)

	var resp oswFrame
	err = m.withRestartRetry(evalCtx, func(w *oswWorkerProcess) error {
		var e error
		resp, e = w.call(evalCtx, oswFrame{
			Type:        oswCmdEvalHistory,
			ReqID:       reqID,
			SessionID:   sessionID,
			DocRevision: docRevision,
			Payload:     payload,
		})
		return e
	})
	if err != nil {
		m.mu.Lock()
		cancelled := docRevision < rec.minActiveRevision
		m.mu.Unlock()
		if cancelled || errors.Is(evalCtx.Err(), context.Canceled) && ctx.Err() == nil {
			return &EvalSessionResult{Revision: docRevision, Status: EvalStatusCancelled, Error: ErrRevisionCancelled.Error()}, ErrRevisionCancelled
		}
		return nil, err
	}

	res, err := decodeEvalResultPayload(resp.Payload, docRevision, opts.Density)
	if err != nil {
		return nil, err
	}
	if res.Status == EvalStatusCancelled {
		return res, ErrRevisionCancelled
	}
	if res.Status != EvalStatusOK {
		msg := res.Error
		if msg == "" {
			msg = fmt.Sprintf("OCCT 评估失败 (step=%d, status=%d)", res.FailedIndex, res.Status)
		}
		return res, errors.New(msg)
	}
	if len(densities) > 1 && opts.Flags&EvalFlagMass != 0 {
		if len(opts.Suppressed) > 0 {
			active := make([]cad.ExactStep, 0, len(plan.Steps))
			for i, step := range plan.Steps {
				if i >= len(opts.Suppressed) || !opts.Suppressed[i] {
					active = append(active, step)
				}
			}
			selected := *plan
			selected.Steps = active
			plan = &selected
		}
		part, err := m.evalFallback(ctx, rec, docRevision, plan, opts.Density)
		if err != nil {
			return part, err
		}
		if res.Model != nil && (res.Model.Solids != part.Model.Solids || math.Abs(part.Model.Volume-res.Model.Volume) > math.Max(1e-5, res.Model.Volume*1e-6)) {
			return nil, fmt.Errorf("当前会话与分体质量的精确几何不一致")
		}
		res.Mass = part.Mass
	}
	return res, nil
}

func (m *SessionManager) evalFallback(ctx context.Context, rec *sessionRecord, docRevision uint64, plan *cad.ExactPlan, density float64) (*EvalSessionResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	stale := docRevision < rec.minActiveRevision
	m.mu.Unlock()
	if stale {
		return &EvalSessionResult{Revision: docRevision, Status: EvalStatusCancelled, Error: ErrRevisionCancelled.Error(), Fallback: true}, ErrRevisionCancelled
	}

	rep, err := evaluatePart(plan, "", nil, density)
	if err != nil {
		return &EvalSessionResult{
			Revision: docRevision,
			Status:   EvalStatusError,
			Error:    err.Error(),
			Fallback: true,
		}, err
	}

	// Re-check staleness after single-shot run completed.
	m.mu.Lock()
	stale = docRevision < rec.minActiveRevision
	m.mu.Unlock()
	if stale {
		return &EvalSessionResult{Revision: docRevision, Status: EvalStatusCancelled, Error: ErrRevisionCancelled.Error(), Fallback: true}, ErrRevisionCancelled
	}

	model := rep.Model
	return &EvalSessionResult{
		Revision: docRevision,
		Status:   EvalStatusOK,
		Model:    &model,
		Mass:     rep.MassProperties,
		Fallback: true,
	}, nil
}

// CancelRevision cancels any in-flight EvalHistory calls for sessionID with docRevision < minRevision.
func (m *SessionManager) CancelRevision(ctx context.Context, sessionID uint64, minRevision uint64) error {
	rec, fallback, err := m.lookupSession(sessionID)
	if err != nil {
		return err
	}

	m.mu.Lock()
	if minRevision > rec.minActiveRevision {
		rec.minActiveRevision = minRevision
	}
	w := m.worker
	m.mu.Unlock()

	if fallback {
		rec.cancelAllInflight()
		return nil
	}
	if w == nil || !w.alive() {
		return nil
	}
	var payload [8]byte
	binary.LittleEndian.PutUint64(payload[:], minRevision)
	_, err = w.call(ctx, oswFrame{
		Type:        oswCmdCancelRevision,
		ReqID:       m.nextReqID.Add(1),
		SessionID:   sessionID,
		DocRevision: minRevision,
		Payload:     payload[:],
	})
	if errors.Is(err, errWorkerDisconnected) {
		return nil
	}
	return err
}

// ExportSession exports the evaluated session shape at docRevision to format ("step" or "iges").
// In persistent mode this streams from the cached TopoDS_Shape without re-evaluating history;
// in fallback mode it invokes single-shot opensolid-occt on the session's last plan.
func (m *SessionManager) ExportSession(ctx context.Context, sessionID uint64, docRevision uint64, format string, w io.Writer) (Report, error) {
	if (format != "step" && format != "iges") || w == nil {
		return Report{}, fmt.Errorf("无效的精确导出参数")
	}
	rec, fallback, err := m.lookupSession(sessionID)
	if err != nil {
		return Report{}, err
	}

	if fallback {
		m.mu.Lock()
		plan := rec.lastPlan
		density := rec.lastDensity
		m.mu.Unlock()
		if plan == nil {
			return Report{}, fmt.Errorf("会话 %d 尚未评估任何特征历史", sessionID)
		}
		return evaluatePart(plan, format, w, density)
	}

	var fmtCode uint8 = 1
	if format == "iges" {
		fmtCode = 2
	}
	payload := []byte{fmtCode, 1, 0, 0} // format, streamBytes=1, pathLen=0

	var resp oswFrame
	err = m.withRestartRetry(ctx, func(proc *oswWorkerProcess) error {
		var e error
		resp, e = proc.call(ctx, oswFrame{
			Type:        oswCmdExportSession,
			ReqID:       m.nextReqID.Add(1),
			SessionID:   sessionID,
			DocRevision: docRevision,
			Payload:     payload,
		})
		return e
	})
	if err != nil {
		return Report{}, err
	}

	rep, rawBytes, err := decodeExportResultPayload(resp.Payload)
	if err != nil {
		return Report{}, err
	}
	if len(rawBytes) == 0 {
		return Report{}, fmt.Errorf("精确导出文件为空")
	}
	if _, err := w.Write(rawBytes); err != nil {
		return Report{}, err
	}
	return rep, nil
}

// Close shuts down the persistent worker process (if running) and closes all sessions.
func (m *SessionManager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	w := m.worker
	m.worker = nil
	for _, rec := range m.sessions {
		rec.cancelAllInflight()
	}
	m.sessions = make(map[uint64]*sessionRecord)
	m.mu.Unlock()

	if w != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, _ = w.call(ctx, oswFrame{
			Type:  oswCmdShutdown,
			ReqID: m.nextReqID.Add(1),
		})
		return w.close()
	}
	return nil
}

func (m *SessionManager) lookupSession(sessionID uint64) (*sessionRecord, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, false, ErrSessionClosed
	}
	rec, ok := m.sessions[sessionID]
	if !ok {
		return nil, false, fmt.Errorf("未找到 OCCT 会话 %d", sessionID)
	}
	return rec, m.fallbackMode, nil
}

func (m *SessionManager) withRestartRetry(ctx context.Context, fn func(*oswWorkerProcess) error) error {
	attempts := max(0, m.cfg.maxRestarts) + 1
	for attempt := 0; attempt < attempts; attempt++ {
		w, err := m.ensureWorker(ctx)
		if err != nil {
			return err
		}
		err = fn(w)
		if err == nil || !errors.Is(err, errWorkerDisconnected) || ctx.Err() != nil {
			return err
		}
		m.discardWorker(w)
		if attempt+1 >= attempts {
			return err
		}
		if rerr := m.restartWorkerAndRestoreSessions(ctx); rerr != nil {
			return rerr
		}
	}
	return errWorkerDisconnected
}

func (m *SessionManager) restartWorkerAndRestoreSessions(ctx context.Context) error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return ErrSessionClosed
	}
	m.restarts++
	snapshots := make([]*sessionRecord, 0, len(m.sessions))
	for _, s := range m.sessions {
		snapshots = append(snapshots, s)
	}
	m.mu.Unlock()

	w, err := m.ensureWorker(ctx)
	if err != nil {
		return err
	}
	for _, rec := range snapshots {
		var payload [8]byte
		binary.LittleEndian.PutUint64(payload[:], math.Float64bits(rec.deflection))
		if _, err := w.call(ctx, oswFrame{
			Type:      oswCmdOpenSession,
			ReqID:     m.nextReqID.Add(1),
			SessionID: rec.id,
			Payload:   payload[:],
		}); err != nil {
			return err
		}
		m.mu.Lock()
		brep := rec.baseBRep
		sha := rec.baseSHA
		m.mu.Unlock()
		if len(brep) > 0 {
			if err := m.sendSetBaseBRep(ctx, w, rec.id, sha, brep); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *SessionManager) ensureWorker(ctx context.Context) (*oswWorkerProcess, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrSessionClosed
	}
	if m.worker != nil && m.worker.alive() {
		w := m.worker
		m.mu.Unlock()
		return w, nil
	}
	m.mu.Unlock()

	exe := m.cfg.workerPath
	if exe == "" {
		var err error
		exe, err = WorkerPath()
		if err != nil {
			return nil, err
		}
	}
	args := append(append([]string(nil), m.cfg.workerArgs...), "--session")
	proc, err := startOSWWorkerProcess(exe, args)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		_ = proc.close()
		return nil, ErrSessionClosed
	}
	if m.worker != nil && m.worker.alive() {
		existing := m.worker
		m.mu.Unlock()
		_ = proc.close()
		return existing, nil
	}
	m.worker = proc
	m.mu.Unlock()
	return proc, nil
}

func (m *SessionManager) discardWorker(w *oswWorkerProcess) {
	m.mu.Lock()
	if m.worker == w {
		m.worker = nil
	}
	m.mu.Unlock()
	if w != nil {
		_ = w.close()
	}
}

func (r *sessionRecord) registerInflight(reqID uint64, cancel context.CancelFunc) {
	r.inflightMu.Lock()
	r.inflight[reqID] = cancel
	r.inflightMu.Unlock()
}

func (r *sessionRecord) unregisterInflight(reqID uint64) {
	r.inflightMu.Lock()
	delete(r.inflight, reqID)
	r.inflightMu.Unlock()
}

func (r *sessionRecord) cancelAllInflight() {
	r.inflightMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(r.inflight))
	for _, fn := range r.inflight {
		cancels = append(cancels, fn)
	}
	r.inflightMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

type syncErrorLog struct {
	mu  sync.Mutex
	buf errorLog
}

func (s *syncErrorLog) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncErrorLog) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

type oswWorkerProcess struct {
	cmd     *exec.Cmd
	workDir string
	stdin   io.WriteCloser
	stdout  io.ReadCloser
	stderr  syncErrorLog

	writeMu   sync.Mutex
	pendingMu sync.Mutex
	pending   map[uint64]chan oswFrame

	doneCh    chan struct{}
	closeOnce sync.Once
	readErr   error
}

func startOSWWorkerProcess(exe string, args []string) (*oswWorkerProcess, error) {
	workDir, err := os.MkdirTemp("", "opensolid-osw-*")
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = workDir
	configureWorker(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = os.RemoveAll(workDir)
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = os.RemoveAll(workDir)
		return nil, err
	}
	p := &oswWorkerProcess{
		cmd:     cmd,
		workDir: workDir,
		stdin:   stdin,
		stdout:  stdout,
		pending: make(map[uint64]chan oswFrame),
		doneCh:  make(chan struct{}),
	}
	cmd.Stderr = &p.stderr
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(workDir)
		return nil, err
	}
	go p.readerLoop()
	return p, nil
}

func (p *oswWorkerProcess) alive() bool {
	select {
	case <-p.doneCh:
		return false
	default:
		return true
	}
}

func (p *oswWorkerProcess) readerLoop() {
	br := bufio.NewReader(p.stdout)
	var readErr error
	for {
		frame, err := readOSWFrame(br)
		if err != nil {
			readErr = err
			break
		}
		p.pendingMu.Lock()
		ch, ok := p.pending[frame.ReqID]
		if ok {
			delete(p.pending, frame.ReqID)
		}
		p.pendingMu.Unlock()
		if ok {
			ch <- frame
			close(ch)
		}
	}
	_ = p.cmd.Wait()
	if p.workDir != "" {
		_ = os.RemoveAll(p.workDir)
	}
	p.readErr = readErr
	p.closeOnce.Do(func() {
		close(p.doneCh)
	})
	p.pendingMu.Lock()
	for reqID, ch := range p.pending {
		delete(p.pending, reqID)
		close(ch)
	}
	p.pendingMu.Unlock()
}

func (p *oswWorkerProcess) call(ctx context.Context, req oswFrame) (oswFrame, error) {
	ch := make(chan oswFrame, 1)
	p.pendingMu.Lock()
	if !p.alive() {
		p.pendingMu.Unlock()
		return oswFrame{}, p.disconnectError()
	}
	p.pending[req.ReqID] = ch
	p.pendingMu.Unlock()

	p.writeMu.Lock()
	werr := writeOSWFrame(p.stdin, req)
	p.writeMu.Unlock()
	if werr != nil {
		p.pendingMu.Lock()
		delete(p.pending, req.ReqID)
		p.pendingMu.Unlock()
		return oswFrame{}, fmt.Errorf("%w: %v", errWorkerDisconnected, werr)
	}

	select {
	case resp, ok := <-ch:
		if !ok {
			return oswFrame{}, p.disconnectError()
		}
		if resp.Type == oswRespError {
			return oswFrame{}, decodeOSWError(resp.Payload)
		}
		return resp, nil
	case <-p.doneCh:
		p.pendingMu.Lock()
		delete(p.pending, req.ReqID)
		p.pendingMu.Unlock()
		return oswFrame{}, p.disconnectError()
	case <-ctx.Done():
		p.pendingMu.Lock()
		delete(p.pending, req.ReqID)
		p.pendingMu.Unlock()
		return oswFrame{}, ctx.Err()
	}
}

func (p *oswWorkerProcess) disconnectError() error {
	msg := p.stderr.String()
	if msg != "" {
		return fmt.Errorf("%w: %s", errWorkerDisconnected, msg)
	}
	if p.readErr != nil {
		return fmt.Errorf("%w: %v", errWorkerDisconnected, p.readErr)
	}
	return errWorkerDisconnected
}

func (p *oswWorkerProcess) close() error {
	var err error
	p.writeMu.Lock()
	if p.stdin != nil {
		_ = p.stdin.Close()
	}
	p.writeMu.Unlock()
	select {
	case <-p.doneCh:
	case <-time.After(500 * time.Millisecond):
		if p.cmd.Process != nil {
			err = p.cmd.Process.Kill()
		}
		<-p.doneCh
	}
	return err
}

func isSessionModeUnsupported(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return containsAny(msg, "Invalid command", "Unknown", "One operation required", "unrecognized option")
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if bytes.Contains([]byte(s), []byte(sub)) {
			return true
		}
	}
	return false
}

func cloneExactPlan(p *cad.ExactPlan) *cad.ExactPlan {
	if p == nil {
		return nil
	}
	cp := new(cad.ExactPlan)
	*cp = *p // The material table is immutable.
	cp.BRep = append([]byte(nil), p.BRep...)
	cp.Steps = make([]cad.ExactStep, len(p.Steps))
	for i, s := range p.Steps {
		cp.Steps[i] = cad.ExactStep{
			Owner:  s.Owner,
			ID:     s.ID,
			Kind:   s.Kind,
			Values: append([]float64(nil), s.Values...),
		}
	}
	return cp
}

// ComputeStepInputDigest deterministically hashes step inputs for session prefix cache matching.
func ComputeStepInputDigest(step cad.ExactStep, suppressed bool, support *cad.FaceRef) [32]byte {
	h := sha256.New()
	var hdr [10]byte
	binary.LittleEndian.PutUint32(hdr[0:4], uint32(step.Kind))
	hdr[4] = boolU8(suppressed)
	hdr[5] = boolU8(support != nil)
	binary.LittleEndian.PutUint32(hdr[6:10], uint32(len(step.Values)))
	h.Write(hdr[:])
	if support != nil {
		h.Write([]byte(support.TopoID))
		var pn [48]byte
		for i, v := range []float64{support.Point.X, support.Point.Y, support.Point.Z, support.Normal.X, support.Normal.Y, support.Normal.Z} {
			binary.LittleEndian.PutUint64(pn[i*8:], math.Float64bits(v))
		}
		h.Write(pn[:])
	}
	var fb [8]byte
	for _, v := range step.Values {
		binary.LittleEndian.PutUint64(fb[:], math.Float64bits(v))
		h.Write(fb[:])
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func encodeEvalHistoryPayload(plan *cad.ExactPlan, opts SessionEvalOptions) ([]byte, error) {
	var buf bytes.Buffer
	writeU32(&buf, opts.Flags)
	writeF64(&buf, opts.Density)
	writeU32(&buf, uint32(len(plan.Steps)))

	for i, step := range plan.Steps {
		suppressed := i < len(opts.Suppressed) && opts.Suppressed[i]
		var support *cad.FaceRef
		if i < len(opts.SupportRefs) {
			support = opts.SupportRefs[i].Face
		}
		digest := ComputeStepInputDigest(step, suppressed, support)
		buf.Write(step.ID[:])
		buf.Write(digest[:])
		writeU32(&buf, uint32(step.Kind))
		buf.WriteByte(boolU8(suppressed))
		buf.WriteByte(boolU8(support != nil))
		buf.WriteByte(0)
		buf.WriteByte(0)
		if support != nil {
			tid := string(support.TopoID)
			if len(tid) > math.MaxUint16 {
				return nil, fmt.Errorf("support TopoID exceeds uint16 length")
			}
			writeU16(&buf, uint16(len(tid)))
			buf.WriteString(tid)
			writeVec3F64(&buf, support.Point)
			writeVec3F64(&buf, support.Normal)
		}
		writeU32(&buf, uint32(len(step.Values)))
		for _, v := range step.Values {
			writeF64(&buf, v)
		}
	}
	return buf.Bytes(), nil
}

func decodeOpenSessionAck(payload []byte) (uint32, string, error) {
	r := bytes.NewReader(payload)
	caps, err := readU32(r)
	if err != nil {
		return 0, "", fmt.Errorf("OpenSession Ack truncated: %w", err)
	}
	vlen, err := readU16(r)
	if err != nil {
		return 0, "", fmt.Errorf("OpenSession Ack version len: %w", err)
	}
	if int(vlen) > r.Len() {
		return 0, "", fmt.Errorf("OpenSession Ack version truncated")
	}
	raw := make([]byte, vlen)
	if _, err := io.ReadFull(r, raw); err != nil {
		return 0, "", err
	}
	return caps, string(raw), nil
}

func decodeOSWError(payload []byte) error {
	r := bytes.NewReader(payload)
	code, err := readU32(r)
	if err != nil {
		return fmt.Errorf("OCCT worker error")
	}
	mlen, err := readU16(r)
	if err != nil || int(mlen) > r.Len() {
		return fmt.Errorf("OCCT worker error (code=%d)", code)
	}
	raw := make([]byte, mlen)
	if _, err := io.ReadFull(r, raw); err != nil {
		return err
	}
	return fmt.Errorf("OCCT worker error (%d): %s", code, string(raw))
}

func decodeEvalResultPayload(payload []byte, rev uint64, density float64) (*EvalSessionResult, error) {
	r := bytes.NewReader(payload)
	status, err := readU32(r)
	if err != nil {
		return nil, fmt.Errorf("EvalResult status: %w", err)
	}
	failedU32, err := readU32(r)
	if err != nil {
		return nil, fmt.Errorf("EvalResult failedIndex: %w", err)
	}
	errMsg, err := readLenPrefixedString16(r)
	if err != nil {
		return nil, fmt.Errorf("EvalResult error message: %w", err)
	}
	stepCount, err := readU32(r)
	if err != nil {
		return nil, fmt.Errorf("EvalResult stepCount: %w", err)
	}
	if stepCount > 4096 {
		return nil, fmt.Errorf("EvalResult stepCount %d exceeds limit", stepCount)
	}
	statuses := make([]SessionStepStatus, stepCount)
	for i := range statuses {
		if _, err := io.ReadFull(r, statuses[i].FeatureUUID[:]); err != nil {
			return nil, err
		}
		st, err := readU32(r)
		if err != nil {
			return nil, err
		}
		msg, err := readLenPrefixedString16(r)
		if err != nil {
			return nil, err
		}
		statuses[i].Status = st
		statuses[i].Message = msg
	}

	var flags [4]byte
	if _, err := io.ReadFull(r, flags[:]); err != nil {
		return nil, fmt.Errorf("EvalResult presence flags: %w", err)
	}
	hasMetrics, hasMoments, hasDelta, hasMesh := flags[0] != 0, flags[1] != 0, flags[2] != 0, flags[3] != 0

	res := &EvalSessionResult{
		Revision:     rev,
		Status:       status,
		FailedIndex:  int32(failedU32),
		Error:        errMsg,
		StepStatuses: statuses,
	}

	if hasMetrics {
		extended, err := readByteBool(r)
		if err != nil {
			return nil, err
		}
		m, err := cad.ReadShapeMetrics(r, extended)
		if err != nil {
			return nil, err
		}
		res.Model = &m
	}
	if hasMoments {
		rawMoments, err := readLenPrefixedBytes32(r)
		if err != nil {
			return nil, err
		}
		var vol float64
		if res.Model != nil {
			vol = res.Model.Volume
		}
		mass, err := readExactMass(rawMoments, vol, nil, density)
		if err != nil {
			return nil, err
		}
		res.Mass = &mass
	}
	if hasDelta {
		rawDelta, err := readLenPrefixedBytes32(r)
		if err != nil {
			return nil, err
		}
		delta, err := decodeTopoHistoryDelta(rawDelta)
		if err != nil {
			return nil, err
		}
		res.Delta = delta
	}
	if hasMesh {
		rawOSBM, err := readLenPrefixedBytes32(r)
		if err != nil {
			return nil, err
		}
		doc, err := DecodeOSBM(rawOSBM)
		if err != nil {
			return nil, err
		}
		res.OSBM = doc
	}
	return res, nil
}

func decodeExportResultPayload(payload []byte) (Report, []byte, error) {
	r := bytes.NewReader(payload)
	status, err := readU32(r)
	if err != nil {
		return Report{}, nil, err
	}
	errMsg, err := readLenPrefixedString16(r)
	if err != nil {
		return Report{}, nil, err
	}
	if status != EvalStatusOK {
		if errMsg == "" {
			errMsg = fmt.Sprintf("OCCT 导出失败 (status=%d)", status)
		}
		return Report{}, nil, errors.New(errMsg)
	}
	extModel, err := readByteBool(r)
	if err != nil {
		return Report{}, nil, err
	}
	model, err := cad.ReadShapeMetrics(r, extModel)
	if err != nil {
		return Report{}, nil, err
	}
	extReadback, err := readByteBool(r)
	if err != nil {
		return Report{}, nil, err
	}
	readback, err := cad.ReadShapeMetrics(r, extReadback)
	if err != nil {
		return Report{}, nil, err
	}
	raw, err := readLenPrefixedBytes32(r)
	if err != nil {
		return Report{}, nil, err
	}
	return Report{
		Kernel:   "OCCT 7.9.3",
		Model:    model,
		Readback: &readback,
	}, raw, nil
}

func encodeTopoHistoryDelta(d *cad.TopoHistoryDelta) []byte {
	var buf bytes.Buffer
	if d == nil {
		writeU32(&buf, 0)
		writeU32(&buf, 0)
		writeU32(&buf, 0)
		return buf.Bytes()
	}
	writeU32(&buf, uint32(len(d.Modified)))
	for _, m := range d.Modified {
		writeLenPrefixedString16(&buf, string(m.OldTopoID))
		writeU32(&buf, uint32(len(m.NewTopoIDs)))
		for _, nid := range m.NewTopoIDs {
			writeLenPrefixedString16(&buf, string(nid))
		}
	}
	writeU32(&buf, uint32(len(d.Generated)))
	for _, g := range d.Generated {
		writeLenPrefixedString16(&buf, string(g))
	}
	writeU32(&buf, uint32(len(d.Deleted)))
	for _, del := range d.Deleted {
		writeLenPrefixedString16(&buf, string(del))
	}
	return buf.Bytes()
}

func decodeTopoHistoryDelta(data []byte) (*cad.TopoHistoryDelta, error) {
	r := bytes.NewReader(data)
	modCount, err := readU32(r)
	if err != nil {
		return nil, err
	}
	if modCount > 1<<18 {
		return nil, fmt.Errorf("TopoHistoryDelta modified count %d exceeds limit", modCount)
	}
	delta := &cad.TopoHistoryDelta{
		Modified: make([]cad.TopoModifiedEntry, modCount),
	}
	for i := range delta.Modified {
		oldStr, err := readLenPrefixedString16(r)
		if err != nil {
			return nil, err
		}
		childCount, err := readU32(r)
		if err != nil {
			return nil, err
		}
		if childCount > 1<<16 {
			return nil, fmt.Errorf("TopoHistoryDelta child count %d exceeds limit", childCount)
		}
		children := make([]cad.TopoID, childCount)
		for j := range children {
			s, err := readLenPrefixedString16(r)
			if err != nil {
				return nil, err
			}
			children[j] = cad.TopoID(s)
		}
		delta.Modified[i] = cad.TopoModifiedEntry{
			OldTopoID:  cad.TopoID(oldStr),
			NewTopoIDs: children,
		}
	}
	genCount, err := readU32(r)
	if err != nil {
		return nil, err
	}
	if genCount > 1<<18 {
		return nil, fmt.Errorf("TopoHistoryDelta generated count %d exceeds limit", genCount)
	}
	delta.Generated = make([]cad.TopoID, genCount)
	for i := range delta.Generated {
		s, err := readLenPrefixedString16(r)
		if err != nil {
			return nil, err
		}
		delta.Generated[i] = cad.TopoID(s)
	}
	delCount, err := readU32(r)
	if err != nil {
		return nil, err
	}
	if delCount > 1<<18 {
		return nil, fmt.Errorf("TopoHistoryDelta deleted count %d exceeds limit", delCount)
	}
	delta.Deleted = make([]cad.TopoID, delCount)
	for i := range delta.Deleted {
		s, err := readLenPrefixedString16(r)
		if err != nil {
			return nil, err
		}
		delta.Deleted[i] = cad.TopoID(s)
	}
	if r.Len() != 0 {
		return nil, fmt.Errorf("TopoHistoryDelta trailing bytes: %d", r.Len())
	}
	return delta, nil
}

func writeLenPrefixedString16(buf *bytes.Buffer, s string) {
	if len(s) > math.MaxUint16 {
		s = s[:math.MaxUint16]
	}
	writeU16(buf, uint16(len(s)))
	buf.WriteString(s)
}

func readLenPrefixedString16(r *bytes.Reader) (string, error) {
	n, err := readU16(r)
	if err != nil {
		return "", err
	}
	if int(n) > r.Len() {
		return "", fmt.Errorf("truncated string (need %d, have %d)", n, r.Len())
	}
	if n == 0 {
		return "", nil
	}
	raw := make([]byte, n)
	if _, err := io.ReadFull(r, raw); err != nil {
		return "", err
	}
	return string(raw), nil
}

func readLenPrefixedBytes32(r *bytes.Reader) ([]byte, error) {
	n, err := readU32(r)
	if err != nil {
		return nil, err
	}
	if n > oswMaxPayload || int(n) > r.Len() {
		return nil, fmt.Errorf("truncated byte block (need %d, have %d)", n, r.Len())
	}
	if n == 0 {
		return nil, nil
	}
	raw := make([]byte, n)
	if _, err := io.ReadFull(r, raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func readByteBool(r *bytes.Reader) (bool, error) {
	b, err := r.ReadByte()
	if err != nil {
		return false, err
	}
	return b != 0, nil
}
