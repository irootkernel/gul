package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2/dolgoraev2connect"
)

type m2CloseProbe struct {
	dolgoraev2connect.RunServiceClient
	closeErr      error
	writer        pb.WriterAuthorityState
	closes, reads int
}

func (p *m2CloseProbe) CloseRun(context.Context, *connect.Request[pb.CloseRunRequest]) (*connect.Response[pb.RunMutationResponse], error) {
	p.closes++
	return nil, p.closeErr
}

func (p *m2CloseProbe) GetRun(context.Context, *connect.Request[pb.GetRunRequest]) (*connect.Response[pb.GetRunResponse], error) {
	p.reads++
	return connect.NewResponse(&pb.GetRunResponse{Run: &pb.RunProjection{
		RunId: "original-run", Lifecycle: pb.RunLifecycle_RUN_LIFECYCLE_CLOSED,
		WriterAuthority: &pb.WriterAuthorityProjection{State: p.writer},
	}}), nil
}

func TestM2PublicCloseObservesLostAcknowledgementWithoutReplay(t *testing.T) {
	for _, writer := range []pb.WriterAuthorityState{pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE, pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE} {
		t.Run(writer.String(), func(t *testing.T) {
			log, err := os.Create(filepath.Join(t.TempDir(), "events"))
			if err != nil {
				t.Fatal(err)
			}
			defer log.Close()
			m := &m2Runner{runner: &runner{evidence: log}}
			probe := &m2CloseProbe{closeErr: connect.NewError(connect.CodeDeadlineExceeded, errors.New("lost ack")), writer: writer}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			defer cancel()
			err = m.closeM2PublicRun(ctx, probe, probe, secondaryCarrierIdentity{}, &pb.RunRef{RunId: "original-run"}, 7)
			if (writer == pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE) != (err == nil) {
				t.Fatalf("writer %s: %v", writer, err)
			}
			if probe.closes != 1 || probe.reads == 0 {
				t.Fatalf("Close replayed or authoritative observation absent: closes=%d reads=%d", probe.closes, probe.reads)
			}
		})
	}
}
