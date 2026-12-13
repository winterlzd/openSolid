package exchange

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// TestOSW1MockWorkerProcess acts as an out-of-process "--session" mock worker
// over stdin/stdout pipes when OPEN_SOLID_TEST_MOCK_SESSION=1 is set.
func TestOSW1MockWorkerProcess(t *testing.T) {
	if os.Getenv("OPEN_SOLID_TEST_MOCK_SESSION") != "1" {
		return
	}
	runMockOSW1Worker()
	os.Exit(0)
}

func runMockOSW1Worker() {
	type mockSession struct {
		id         uint64
		deflection float64
		baseBRep   []byte
		minRev     uint64
		lastRev    uint64
		lastStepN  int
		cached     [][32]byte
	}

	var mu sync.Mutex
	sessions := make(map[uint64]*mockSession)
	cancelChans := make(map[uint64]map[uint64]chan struct{}) // sessionID -> rev -> closed on cancel

	var writeMu sync.Mutex
	bw := bufio.NewWriter(os.Stdout)
	send := func(f oswFrame) {
		writeMu.Lock()
		_ = writeOSWFrame(bw, f)
		_ = bw.Flush()
		writeMu.Unlock()
	}

	br := bufio.NewReader(os.Stdin)
	for {
		frame, err := readOSWFrame(br)
		if err != nil {
			return
		}
		switch frame.Type {
		case oswCmdShutdown:
			send(oswFrame{Type: oswRespAck, ReqID: frame.ReqID})
			return

		case oswCmdOpenSession:
			r := bytes.NewReader(frame.Payload)
			defl, _ := readF64(r)
			mu.Lock()
			sessions[frame.SessionID] = &mockSession{id: frame.SessionID, deflection: defl}
			cancelChans[frame.SessionID] = make(map[uint64]chan struct{})
			mu.Unlock()
			var ack bytes.Buffer
			writeU32(&ack, 0x07)
			writeLenPrefixedString16(&ack, "OCCT 7.9.3-mock")
			send(oswFrame{Type: oswRespAck, ReqID: frame.ReqID, SessionID: frame.SessionID, Payload: ack.Bytes()})

		case oswCmdCloseSession:
			mu.Lock()
			delete(sessions, frame.SessionID)
			delete(cancelChans, frame.SessionID)
			mu.Unlock()
			send(oswFrame{Type: oswRespAck, ReqID: frame.ReqID, SessionID: frame.SessionID})

		case oswCmdSetBaseBRep:
			if len(frame.Payload) < 36 {
				return
			}
			brepLen := binary.LittleEndian.Uint32(frame.Payload[32:36])
			brep := append([]byte(nil), frame.Payload[36:36+brepLen]...)
			mu.Lock()
			if s, ok := sessions[frame.SessionID]; ok {
				s.baseBRep = brep
			}
			mu.Unlock()
			send(oswFrame{Type: oswRespAck, ReqID: frame.ReqID, SessionID: frame.SessionID})

		case oswCmdCancelRevision:
			minRev := binary.LittleEndian.Uint64(frame.Payload[:8])
			mu.Lock()
			if s, ok := sessions[frame.SessionID]; ok && minRev > s.minRev {
				s.minRev = minRev
			}
			for rev, ch := range cancelChans[frame.SessionID] {
				if rev < minRev {
					close(ch)
					delete(cancelChans[frame.SessionID], rev)
				}
			}
			mu.Unlock()
			send(oswFrame{Type: oswRespAck, ReqID: frame.ReqID, SessionID: frame.SessionID, DocRevision: minRev})

		case oswCmdEvalHistory:
			go func(req oswFrame) {
				r := bytes.NewReader(req.Payload)
				flags, _ := readU32(r)
				_, _ = readF64(r) // density
				stepCount, _ := readU32(r)

				var uuids [][16]byte
				var digests [][32]byte
				var firstVal float64
				for i := 0; i < int(stepCount); i++ {
					var uuid [16]byte
					var dig [32]byte
					_, _ = io.ReadFull(r, uuid[:])
					_, _ = io.ReadFull(r, dig[:])
					_, _ = readU32(r) // kind
					_, _ = r.ReadByte()
					hasSup, _ := r.ReadByte()
					_, _ = r.ReadByte()
					_, _ = r.ReadByte()
					if hasSup != 0 {
						_, _ = readLenPrefixedString16(r)
						_, _ = readVec3F64(r)
						_, _ = readVec3F64(r)
					}
					vc, _ := readU32(r)
					for vi := 0; vi < int(vc); vi++ {
						v, _ := readF64(r)
						if i == 0 && vi == 8 {
							firstVal = v
						}
					}
					uuids = append(uuids, uuid)
					digests = append(digests, dig)
				}

				// Sentinel value triggers an intentional worker crash once (when crash marker file still exists).
				if crashMarker := os.Getenv("OPEN_SOLID_MOCK_CRASH_MARKER"); crashMarker != "" && firstVal == 999.0 {
					if _, err := os.Stat(crashMarker); err == nil {
						_ = os.Remove(crashMarker)
						os.Exit(42)
					}
				}

				// Sentinel DocRevision == 100 pauses until CancelRevision arrives (to test mid-flight cancellation).
				if req.DocRevision == 100 {
					ch := make(chan struct{})
					mu.Lock()
					if s, ok := sessions[req.SessionID]; ok && req.DocRevision < s.minRev {
						mu.Unlock()
						send(oswFrame{
							Type: oswRespEvalResult, ReqID: req.ReqID, SessionID: req.SessionID, DocRevision: req.DocRevision,
							Payload: buildMockCancelledEvalPayload(),
						})
						return
					}
					cancelChans[req.SessionID][req.DocRevision] = ch
					mu.Unlock()
					select {
					case <-ch:
						send(oswFrame{
							Type: oswRespEvalResult, ReqID: req.ReqID, SessionID: req.SessionID, DocRevision: req.DocRevision,
							Payload: buildMockCancelledEvalPayload(),
						})
						return
					case <-time.After(3 * time.Second):
					}
				}

				mu.Lock()
				s := sessions[req.SessionID]
				if s != nil {
					s.lastRev = req.DocRevision
					s.lastStepN = int(stepCount)
					s.cached = digests
				}
				mu.Unlock()

				payload := buildMockEvalPayload(req.DocRevision, flags, uuids)
				send(oswFrame{
					Type:        oswRespEvalResult,
					ReqID:       req.ReqID,
					SessionID:   req.SessionID,
					DocRevision: req.DocRevision,
					Payload:     payload,
				})
			}(frame)

		case oswCmdExportSession:
			formatCode := frame.Payload[0]
			mu.Lock()
			s := sessions[frame.SessionID]
			hasState := s != nil && s.lastStepN > 0
			mu.Unlock()

			var out bytes.Buffer
			writeU32(&out, EvalStatusOK)
			if !hasState {
				out.Reset()
				writeU32(&out, EvalStatusError)
				writeLenPrefixedString16(&out, "no cached shape")
			} else {
				writeLenPrefixedString16(&out, "")
				writeMockMetrics(&out, 6000, 2200)
				writeMockMetrics(&out, 6000, 2200)
				var data []byte
				if formatCode == 1 {
					data = []byte("ISO-10303-21;\nEND-ISO-10303-21;\n")
				} else {
					data = []byte("Mock IGES stream\n")
				}
				writeU32(&out, uint32(len(data)))
				out.Write(data)
			}
			send(oswFrame{
				Type:        oswRespExportResult,
				ReqID:       frame.ReqID,
				SessionID:   frame.SessionID,
				DocRevision: frame.DocRevision,
				Payload:     out.Bytes(),
			})
		}
	}
}

func buildMockCancelledEvalPayload() []byte {
	var buf bytes.Buffer
	writeU32(&buf, EvalStatusCancelled)
	writeU32(&buf, ^uint32(0)) // -1
	writeLenPrefixedString16(&buf, "cancelled by newer revision")
	writeU32(&buf, 0) // stepStatuses
	buf.Write([]byte{0, 0, 0, 0})
	return buf.Bytes()
}

func writeMockMetrics(buf *bytes.Buffer, vol, area float64) {
	buf.WriteByte(0) // non-extended 44 bytes
	writeF64(buf, vol)
	writeF64(buf, area)
	for _, v := range []uint32{1, 1, 6, 12, 8, 6, 0} {
		writeU32(buf, v)
	}
}

func buildMockEvalPayload(rev uint64, flags uint32, uuids [][16]byte) []byte {
	var buf bytes.Buffer
	writeU32(&buf, EvalStatusOK)
	writeU32(&buf, ^uint32(0))
	writeLenPrefixedString16(&buf, "")
	writeU32(&buf, uint32(len(uuids)))
	for _, id := range uuids {
		buf.Write(id[:])
		writeU32(&buf, EvalStatusOK)
		writeLenPrefixedString16(&buf, "ok")
	}
	hasMetrics := flags&EvalFlagMesh != 0 || flags&EvalFlagMass != 0
	hasMass := flags&EvalFlagMass != 0
	hasDelta := flags&EvalFlagHistoryDelta != 0
	hasMesh := flags&EvalFlagMesh != 0
	buf.Write([]byte{boolU8(hasMetrics), boolU8(hasMass), boolU8(hasDelta), boolU8(hasMesh)})

	const vol = 6000.0
	if hasMetrics {
		writeMockMetrics(&buf, vol, 2200.0)
	}
	if hasMass {
		var mb bytes.Buffer
		mb.WriteString("OMG1")
		writeU32(&mb, 1)
		for _, v := range [10]float64{vol, 10, 5, 10, 1000, 1000, 1000, 0, 0, 0} {
			writeF64(&mb, v)
		}
		writeU32(&buf, uint32(mb.Len()))
		buf.Write(mb.Bytes())
	}
	if hasDelta {
		db := encodeTopoHistoryDelta(&cad.TopoHistoryDelta{
			Modified: []cad.TopoModifiedEntry{
				{OldTopoID: "f1:top", NewTopoIDs: []cad.TopoID{"f1:top_v2"}},
				{OldTopoID: "f1:side", NewTopoIDs: []cad.TopoID{"f1:side#a", "f1:side#b"}},
			},
			Generated: []cad.TopoID{"f2:wall"},
			Deleted:   []cad.TopoID{"f1:old_pocket"},
		})
		writeU32(&buf, uint32(len(db)))
		buf.Write(db)
	}
	if hasMesh {
		tess := &cad.Tessellation{
			BodyID:    "mock_body",
			Positions: []float64{0, 0, 0, 10, 0, 0, 0, 10, 0},
			Normals:   []float64{0, 0, 1, 0, 0, 1, 0, 0, 1},
			Triangles: 1,
			Volume:    vol,
			Area:      2200,
			FaceGroups: []cad.FaceGroup{
				{ID: "f1:top_v2", FeatureID: "f1", SurfaceKind: cad.SurfacePlane, Planar: true, TriStart: 0, TriCount: 1},
			},
		}
		ob, _ := EncodeOSBM(rev, true, tess)
		writeU32(&buf, uint32(len(ob)))
		buf.Write(ob)
	}
	return buf.Bytes()
}

func newMockSessionManager(t *testing.T, opts ...SessionManagerOption) *SessionManager {
	t.Helper()
	t.Setenv("OPEN_SOLID_TEST_MOCK_SESSION", "1")
	baseOpts := []SessionManagerOption{
		WithWorkerPath(os.Args[0]),
		WithWorkerArgs("-test.run=^TestOSW1MockWorkerProcess$", "--"),
		WithFallbackSingleShot(false),
	}
	return NewSessionManager(append(baseOpts, opts...)...)
}

func sampleExtrudePlan(depth float64) *cad.ExactPlan {
	d := cad.NewDocument()
	sk := addRectSketch(d, "Rect", cad.PlaneXY(), 0, 0, 20, 15)
	d.Features = append(d.Features, &cad.Feature{
		ID:       d.NewID("f"),
		Name:     "Boss",
		Kind:     cad.FeatExtrude,
		SketchID: sk.ID,
		Op:       "boss",
		Depth:    depth,
	})
	b := d.Rebuild()
	plan, _ := d.ExactHistory(b)
	return plan
}

func TestSessionManagerPersistentMockProtocolAndCancel(t *testing.T) {
	mgr := newMockSessionManager(t)
	defer mgr.Close()

	ctx := context.Background()
	info, err := mgr.OpenSession(ctx, 0.02)
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	if info.Fallback || info.KernelVersion != "OCCT 7.9.3-mock" || info.Capabilities != 0x7 {
		t.Fatalf("unexpected session info: %+v", info)
	}

	if err := mgr.SetBaseBRep(ctx, info.SessionID, []byte("MOCK_BREP_BYTES")); err != nil {
		t.Fatalf("SetBaseBRep: %v", err)
	}

	// Start rev=100 (blocks in mock worker until CancelRevision >= 101 arrives).
	type evalOut struct {
		res *EvalSessionResult
		err error
	}
	done := make(chan evalOut, 1)
	go func() {
		r, e := mgr.EvalHistory(ctx, info.SessionID, 100, SessionEvalOptions{
			Plan: sampleExtrudePlan(10),
		})
		done <- evalOut{r, e}
	}()

	time.Sleep(50 * time.Millisecond)
	if err := mgr.CancelRevision(ctx, info.SessionID, 101); err != nil {
		t.Fatalf("CancelRevision: %v", err)
	}
	out := <-done
	if !errors.Is(out.err, ErrRevisionCancelled) || out.res == nil || out.res.Status != EvalStatusCancelled {
		t.Fatalf("expected ErrRevisionCancelled for rev=100, got res=%+v err=%v", out.res, out.err)
	}

	// Now evaluate rev=101 -> succeeds with Model, Mass, TopoHistoryDelta, and OSBM mesh.
	res, err := mgr.EvalHistory(ctx, info.SessionID, 101, SessionEvalOptions{
		Plan:        sampleExtrudePlan(20),
		SupportRefs: []SessionStepSupportRef{{Face: &cad.FaceRef{TopoID: "f1:top", Normal: cad.V3(0, 0, 1)}}},
	})
	if err != nil {
		t.Fatalf("EvalHistory rev=101: %v", err)
	}
	if res.Model == nil || res.Model.Volume != 6000 || res.Mass == nil || res.Delta == nil || res.OSBM == nil {
		t.Fatalf("incomplete EvalSessionResult: %+v", res)
	}
	if len(res.OSBM.Bodies) != 1 || res.OSBM.Bodies[0].Tessellation.FaceGroups[0].ID != "f1:top_v2" {
		t.Fatalf("unexpected OSBM result: %+v", res.OSBM)
	}
	if len(res.Delta.Modified) != 2 || len(res.Delta.Deleted) != 1 {
		t.Fatalf("unexpected TopoHistoryDelta: %+v", res.Delta)
	}

	var stepBuf bytes.Buffer
	rep, err := mgr.ExportSession(ctx, info.SessionID, 101, "step", &stepBuf)
	if err != nil {
		t.Fatalf("ExportSession(step): %v", err)
	}
	if !strings.Contains(stepBuf.String(), "ISO-10303-21;") || rep.Readback == nil || rep.Readback.Volume != 6000 {
		t.Fatalf("unexpected export result: rep=%+v body=%q", rep, stepBuf.String())
	}

	if err := mgr.CloseSession(ctx, info.SessionID); err != nil {
		t.Fatalf("CloseSession: %v", err)
	}
}

func TestSessionManagerAutoRestartOnWorkerCrash(t *testing.T) {
	crashMarker := t.TempDir() + "/crash_once"
	if err := os.WriteFile(crashMarker, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPEN_SOLID_MOCK_CRASH_MARKER", crashMarker)

	mgr := newMockSessionManager(t, WithMaxRestarts(2))
	defer mgr.Close()

	ctx := context.Background()
	info, err := mgr.OpenSession(ctx, 0.025)
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.SetBaseBRep(ctx, info.SessionID, []byte("PERSISTED_BREP")); err != nil {
		t.Fatal(err)
	}

	// Depth=999 triggers one crash on the mock worker; SessionManager must restart,
	// replay OpenSession + SetBaseBRep, and succeed on retry.
	res, err := mgr.EvalHistory(ctx, info.SessionID, 1, SessionEvalOptions{
		Plan: sampleExtrudePlan(999),
	})
	if err != nil {
		t.Fatalf("expected transparent recovery after crash, got err=%v", err)
	}
	if res.Status != EvalStatusOK || mgr.RestartCount() != 1 {
		t.Fatalf("expected RestartCount=1 and EvalStatusOK, got restarts=%d status=%d", mgr.RestartCount(), res.Status)
	}
}

func TestSessionManagerLiveOCCTFallback(t *testing.T) {
	requireOCCT(t)
	ctx := context.Background()

	// Without fallback enabled, staged binary without --session returns an error.
	strictMgr := NewSessionManager(WithFallbackSingleShot(false))
	defer strictMgr.Close()
	if _, err := strictMgr.OpenSession(ctx, 0.025); err == nil {
		t.Log("staged opensolid-occt already supports --session")
	}

	// With default fallback enabled, SessionManager succeeds seamlessly against staged opensolid-occt.
	mgr := NewSessionManager()
	defer mgr.Close()

	info, err := mgr.OpenSession(ctx, 0.025)
	if err != nil {
		t.Fatalf("OpenSession fallback: %v", err)
	}
	if !mgr.IsFallback() || !info.Fallback {
		t.Log("staged opensolid-occt ran in native --session mode")
	}

	plan := sampleExtrudePlan(10) // 20 x 15 x 10 = 3000 mm^3
	res, err := mgr.EvalHistory(ctx, info.SessionID, 1, SessionEvalOptions{
		Plan:    plan,
		Density: 2700,
	})
	if err != nil {
		t.Fatalf("EvalHistory fallback: %v", err)
	}
	assertRelNear(t, "fallback.Volume", res.Model.Volume, 3000, 1e-9)
	assertRelNear(t, "fallback.Area", res.Model.Area, 2*(300+200+150), 1e-9)
	if res.Mass == nil {
		t.Fatalf("expected Mass properties")
	}
	assertRelNear(t, "fallback.Mass", res.Mass.Mass, 3000*2700e-9, 1e-9)
	if d := res.Mass.CenterOfMass.Dist(cad.V3(10, 7.5, 5)); d > 1e-8 {
		t.Fatalf("fallback.COM: got %v want (10, 7.5, 5)", res.Mass.CenterOfMass)
	}

	var stepBuf bytes.Buffer
	stepRep, err := mgr.ExportSession(ctx, info.SessionID, 1, "step", &stepBuf)
	if err != nil {
		t.Fatalf("ExportSession(step): %v", err)
	}
	if !strings.Contains(stepBuf.String(), "ISO-10303-21;") || stepRep.Readback == nil {
		t.Fatalf("invalid STEP export in fallback")
	}
	assertRelNear(t, "fallback.step.readback", stepRep.Readback.Volume, 3000, 1e-9)

	var igesBuf bytes.Buffer
	igesRep, err := mgr.ExportSession(ctx, info.SessionID, 1, "iges", &igesBuf)
	if err != nil {
		t.Fatalf("ExportSession(iges): %v", err)
	}
	if igesBuf.Len() == 0 || igesRep.Readback == nil {
		t.Fatalf("invalid IGES export in fallback")
	}
	assertRelNear(t, "fallback.iges.readback", igesRep.Readback.Volume, 3000, 1e-9)

	// CancelRevision supersedes older revisions in fallback mode as well.
	if err := mgr.CancelRevision(ctx, info.SessionID, 5); err != nil {
		t.Fatalf("CancelRevision: %v", err)
	}
	if _, err := mgr.EvalHistory(ctx, info.SessionID, 4, SessionEvalOptions{Plan: plan}); !errors.Is(err, ErrRevisionCancelled) {
		t.Fatalf("expected ErrRevisionCancelled for stale rev=4, got %v", err)
	}

	if err := mgr.CloseSession(ctx, info.SessionID); err != nil {
		t.Fatalf("CloseSession: %v", err)
	}
	if math.Abs(res.Model.Volume-3000) > 1e-8 {
		t.Fatalf("unexpected volume drift")
	}
}
