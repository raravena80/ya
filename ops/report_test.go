package ops

import (
	"context"
	"testing"

	"github.com/raravena80/ya/common"
)

func TestExecuteReportGuardrailsAndDryRun(t *testing.T) {
	// 1. Read-only blocks destructive SSH command
	rep := ExecuteReport(context.Background(),
		common.SetOp("ssh"),
		common.SetMachines([]string{"host1", "host2"}),
		common.SetCmd("rm -rf /var/lib/data"),
		common.SetReadOnly(true),
	)
	if rep.OK || rep.Summary.Failed != 2 || rep.Results[0].ErrorCategory != "policy_blocked" {
		t.Fatalf("expected policy_blocked on destructive command, got: %+v", rep)
	}

	// 2. Read-only blocks SCP transfers
	repSCP := ExecuteReport(context.Background(),
		common.SetOp("scp"),
		common.SetMachines([]string{"host1"}),
		common.SetSource("/tmp/a"),
		common.SetDestination("/tmp/b"),
		common.SetReadOnly(true),
	)
	if repSCP.OK || repSCP.Results[0].ErrorCategory != "policy_blocked" {
		t.Fatalf("expected policy_blocked on read-only scp, got: %+v", repSCP)
	}

	// 3. Dry-run with deduplication and diff succeeds without connecting
	repDry := ExecuteReport(context.Background(),
		common.SetOp("ssh"),
		common.SetMachines([]string{"host1", "host2"}),
		common.SetCmd("uptime"),
		common.SetDryRun(true),
		common.SetDiff(true),
	)
	if !repDry.OK || repDry.Summary.Succeeded != 2 || len(repDry.UniqueOutputs) != 2 || repDry.UniqueOutputs[1].Diff == "" {
		t.Fatalf("unexpected dry-run report: %+v", repDry)
	}

	// 4. Canary aborts remaining hosts when canary fails
	repCanary := ExecuteReport(context.Background(),
		common.SetOp("ssh"),
		common.SetMachines([]string{"127.0.0.1", "127.0.0.2", "127.0.0.3"}),
		common.SetPort(2223), // unused port -> connection refused
		common.SetCmd("uptime"),
		common.SetTimeout(1),
		common.SetCanary(1),
		common.SetInsecureHost(true),
	)
	if repCanary.OK || repCanary.Summary.Failed != 1 || repCanary.Summary.Skipped != 2 {
		t.Fatalf("expected 1 failed canary and 2 skipped hosts, got: %+v", repCanary.Summary)
	}
}
