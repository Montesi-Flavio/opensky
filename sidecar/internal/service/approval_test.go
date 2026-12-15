package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agent"
)

func assertServiceErrorCode(t *testing.T, err error, want string) {
	t.Helper()
	var svcErr *Error
	if !errors.As(err, &svcErr) {
		t.Fatalf("error = %v, want *service.Error", err)
	}
	if svcErr.Code != want {
		t.Fatalf("error code = %q, want %q", svcErr.Code, want)
	}
}

func TestApprovalBrokerConfirmAllowAndDeny(t *testing.T) {
	broker := newApprovalBroker(time.Second)

	pending, err := broker.Prepare(agent.ApprovalRequest{
		TaskID:     "task_1",
		ToolCallID: "call_1",
		ToolName:   "click",
	})
	if err != nil {
		t.Fatalf("Prepare(): %v", err)
	}
	if pending.RequestID != "apr_1" {
		t.Fatalf("request ID = %q, want apr_1", pending.RequestID)
	}
	if err := broker.Confirm("apr_1", true); err != nil {
		t.Fatalf("Confirm allow: %v", err)
	}
	decision, err := pending.Wait(context.Background())
	if err != nil {
		t.Fatalf("Wait(): %v", err)
	}
	if !decision.Allowed {
		t.Fatalf("decision = %+v, want allowed", decision)
	}

	pending2, err := broker.Prepare(agent.ApprovalRequest{TaskID: "task_1", ToolName: "type"})
	if err != nil {
		t.Fatalf("Prepare second: %v", err)
	}
	if err := broker.Confirm(pending2.RequestID, false); err != nil {
		t.Fatalf("Confirm deny: %v", err)
	}
	decision2, err := pending2.Wait(context.Background())
	if err != nil {
		t.Fatalf("Wait second: %v", err)
	}
	if decision2.Allowed || decision2.Reason != "user denied the action" {
		t.Fatalf("decision2 = %+v, want denied", decision2)
	}

	err = broker.Confirm("apr_missing", true)
	assertServiceErrorCode(t, err, CodeApprovalNotFound)

	// A request ID is single-use.
	err = broker.Confirm("apr_1", true)
	assertServiceErrorCode(t, err, CodeApprovalNotFound)
}

func TestApprovalBrokerTimeout(t *testing.T) {
	broker := newApprovalBroker(20 * time.Millisecond)
	pending, err := broker.Prepare(agent.ApprovalRequest{TaskID: "task_1", ToolName: "click"})
	if err != nil {
		t.Fatalf("Prepare(): %v", err)
	}
	decision, err := pending.Wait(context.Background())
	if err != nil {
		t.Fatalf("Wait(): %v", err)
	}
	if decision.Allowed || decision.Reason != "approval timed out" {
		t.Fatalf("decision = %+v, want timeout denial", decision)
	}
	err = broker.Confirm(pending.RequestID, true)
	assertServiceErrorCode(t, err, CodeApprovalNotFound)
}

func TestApprovalBrokerContextCancel(t *testing.T) {
	broker := newApprovalBroker(time.Second)
	pending, err := broker.Prepare(agent.ApprovalRequest{TaskID: "task_1", ToolName: "click"})
	if err != nil {
		t.Fatalf("Prepare(): %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = pending.Wait(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait err = %v, want context.Canceled", err)
	}
	err = broker.Confirm(pending.RequestID, true)
	assertServiceErrorCode(t, err, CodeApprovalNotFound)
}

func TestApprovalBrokerClearTask(t *testing.T) {
	broker := newApprovalBroker(time.Second)
	pending1, err := broker.Prepare(agent.ApprovalRequest{TaskID: "task_1", ToolName: "click"})
	if err != nil {
		t.Fatalf("Prepare task1: %v", err)
	}
	pending2, err := broker.Prepare(agent.ApprovalRequest{TaskID: "task_2", ToolName: "click"})
	if err != nil {
		t.Fatalf("Prepare task2: %v", err)
	}
	broker.ClearTask("task_1")
	if err := broker.Confirm(pending1.RequestID, true); err == nil {
		t.Fatal("expected cleared task approval to be gone")
	}
	if err := broker.Confirm(pending2.RequestID, true); err != nil {
		t.Fatalf("other task approval should remain: %v", err)
	}
	decision, err := pending2.Wait(context.Background())
	if err != nil || !decision.Allowed {
		t.Fatalf("unexpected decision: %+v err=%v", decision, err)
	}
}
