package exchange

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestWorkerTransferDeadlines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent, stop := context.WithCancel(t.Context())
		defer stop()
		short, release := context.WithTimeout(t.Context(), time.Minute)
		defer release()
		limited, done := workerContext(short, "export-step")
		defer done()
		interrupted, finish := workerContext(parent, "export-assembly")
		defer finish()
		ordinary, closeJob := workerContext(t.Context(), "inspect")
		defer closeJob()
		var transfers []context.Context
		for _, mode := range []string{"compare", "inspect-assembly", "import-step", "import-iges", "import-sldprt", "export-step", "export-iges", "export-assembly", "import-assembly", "write-step", "write-iges", "write-assembly"} {
			ctx, cancel := workerContext(t.Context(), mode)
			defer cancel()
			transfers = append(transfers, ctx)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if limited.Err() != context.DeadlineExceeded || ordinary.Err() != nil {
			t.Fatal("caller deadline was not scoped to its request")
		}
		time.Sleep(time.Minute)
		stop()
		synctest.Wait()
		if ordinary.Err() != context.DeadlineExceeded || interrupted.Err() != context.Canceled {
			t.Fatal("ordinary worker timeout or transfer cancellation failed")
		}
		for _, ctx := range transfers {
			if ctx.Err() != nil {
				t.Fatal("transfer expired before readback", ctx.Err())
			}
		}
		time.Sleep(4 * time.Minute)
		synctest.Wait()
		for _, ctx := range transfers {
			if ctx.Err() != context.DeadlineExceeded {
				t.Fatal("unbounded transfer")
			}
		}
	})
}
