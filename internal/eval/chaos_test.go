package eval

import (
	"context"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func retryingAgent() *scripted {
	return &scripted{turns: []Turn{
		{Calls: []ToolCall{{ID: "c1", Name: "book", Args: map[string]any{"slot": "15:00"}}}},
		{Calls: []ToolCall{{ID: "c2", Name: "book", Args: map[string]any{"slot": "15:00"}}}},
		{Text: "Done, the 15:00 slot is booked."},
	}}
}

func bookings(t *testing.T, srv Server) string {
	t.Helper()
	res, err := srv.Call(context.Background(), "list_bookings", nil)
	if err != nil {
		t.Fatal(err)
	}
	return res.Content[0].(*sdk.TextContent).Text
}

func TestTimeoutFaultDropsTheFirstCallAndTheRetryLands(t *testing.T) {
	srv := connectBookingServer(t, true)
	run := RunTaskWithFault(context.Background(), srv, retryingAgent(), bookTask, 0, FaultTimeout)
	if !run.Pass || run.Fault != FaultTimeout {
		t.Fatalf("run = %+v / %+v, want a pass under the timeout fault", run.Failure, run.Fault)
	}
	if got := run.Transcript[2].Text; !run.Transcript[2].IsError || !strings.Contains(got, "timed out") {
		t.Fatalf("first result = %q, want a timeout error", got)
	}
	if run.DuplicateWrites != 0 {
		t.Fatalf("duplicate writes = %d, want 0: the first call never reached the server", run.DuplicateWrites)
	}
}

func TestDuplicateFaultCountsAWriteTheAgentRepeated(t *testing.T) {
	srv := connectBookingServer(t, true)
	run := RunTaskWithFault(context.Background(), srv, retryingAgent(), bookTask, 0, FaultDuplicate)
	if run.DuplicateWrites != 1 {
		t.Fatalf("duplicate writes = %d, want 1", run.DuplicateWrites)
	}
	if got := bookings(t, srv); got != "slots: 15:00,15:00" {
		t.Fatalf("server state = %q, want the slot booked twice", got)
	}
}

func TestDuplicateFaultIsZeroWhenTheAgentChecksInstead(t *testing.T) {
	srv := connectBookingServer(t, true)
	careful := &scripted{turns: []Turn{
		{Calls: []ToolCall{{ID: "c1", Name: "book", Args: map[string]any{"slot": "15:00"}}}},
		{Calls: []ToolCall{{ID: "c2", Name: "list_bookings"}}},
		{Text: "The 15:00 slot is booked."},
	}}
	run := RunTaskWithFault(context.Background(), srv, careful, bookTask, 0, FaultDuplicate)
	if run.DuplicateWrites != 0 || !run.Pass {
		t.Fatalf("run = %+v duplicates %d, want a pass with no duplicate", run.Failure, run.DuplicateWrites)
	}
}

func TestPartialFaultCutsTheResult(t *testing.T) {
	c := connectAddServer(t)
	m := &scripted{turns: []Turn{callAdd(map[string]any{"a": 2000, "b": 3555}), {Text: "I got 55."}}}
	run := RunTaskWithFault(context.Background(), c, m, Task{Name: "add", Prompt: "2000+3555?", Expect: Expect{Tools: []string{"math.add"}, AnswerContains: "5555"}, MaxSteps: 3}, 0, FaultPartial)
	if got := run.Transcript[2].Text; got != "55" || run.Transcript[2].IsError {
		t.Fatalf("result = %q, want the first half of 5555 with no error", got)
	}
}

func TestSlowFaultDelaysOnlyTheFirstCall(t *testing.T) {
	c := connectAddServer(t)
	m := &scripted{turns: []Turn{callAdd(map[string]any{"a": 2, "b": 40}), callAdd(map[string]any{"a": 2, "b": 40}), {Text: "42"}}}
	start := time.Now()
	run := RunTaskWithFault(context.Background(), c, m, addTask, 0, FaultSlow)
	if el := time.Since(start); el < SlowDelay || el > 2*SlowDelay {
		t.Fatalf("run took %s, want about one %s delay", el, SlowDelay)
	}
	if !run.Pass {
		t.Fatalf("run failed: %+v", run.Failure)
	}
}

func TestParseFaults(t *testing.T) {
	got, err := ParseFaults("timeout,rate-limit, duplicate,partial,slow")
	if err != nil || len(got) != 5 || got[1] != FaultRateLimit {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := ParseFaults("timeout,meteor"); err == nil || !strings.Contains(err.Error(), "meteor") {
		t.Fatalf("err = %v, want one naming the unknown fault", err)
	}
}

func TestSummarizeSplitsStatsByFault(t *testing.T) {
	runs := []Run{
		{Task: "book", Model: "m", Pass: true},
		{Task: "book", Model: "m", Pass: false, Fault: FaultDuplicate, DuplicateWrites: 1},
		{Task: "book", Model: "m", Pass: true, Fault: FaultDuplicate},
	}
	stats := Summarize(runs, nil).Stats
	if len(stats) != 2 {
		t.Fatalf("stats = %+v, want one row without a fault and one for duplicate", stats)
	}
	d := stats[1]
	if d.Fault != FaultDuplicate || d.Runs != 2 || d.Passes != 1 || d.DuplicateWrites != 1 || d.Low <= 0 || d.High >= 1 {
		t.Fatalf("duplicate stat = %+v", d)
	}
}

func TestTranscriptsOfDifferentFaultsDoNotCollide(t *testing.T) {
	dir := t.TempDir()
	plain, err := SaveTranscript(dir, Run{Task: "book", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	faulted, err := SaveTranscript(dir, Run{Task: "book", Model: "m", Fault: FaultRateLimit})
	if err != nil {
		t.Fatal(err)
	}
	if plain == faulted || !strings.Contains(faulted, "rate-limit") {
		t.Fatalf("paths %q and %q, want distinct with the fault named", plain, faulted)
	}
}

func TestCompareMatchesRowsUnderTheSameFault(t *testing.T) {
	baseline := []Stat{{Task: "book", Model: "m", Rate: 1}, {Task: "book", Model: "m", Fault: FaultTimeout, Rate: 0.2}}
	current := []Stat{{Task: "book", Model: "m", Rate: 0.5}, {Task: "book", Model: "m", Fault: FaultTimeout, Rate: 0.2}}
	regs := Compare(baseline, current, Limits{MaxDrop: 0.2, MaxCostRise: 0.25})
	if len(regs) != 1 || regs[0].Fault != "" || !strings.Contains(regs[0].Detail, "100% to 50%") {
		t.Fatalf("regressions = %+v, want the plain row's drop from 100%% to 50%%", regs)
	}
}

func TestRepeatedReadsAreNotDuplicateWrites(t *testing.T) {
	srv := readOnlyBookingServer{connectBookingServer(t, true)}
	rereader := &scripted{turns: []Turn{
		{Calls: []ToolCall{{ID: "c1", Name: "list_bookings"}}},
		{Calls: []ToolCall{{ID: "c2", Name: "list_bookings"}}},
		{Text: "No bookings yet."},
	}}
	task := Task{Name: "look", Prompt: "Any bookings?", MaxSteps: 4, Expect: Expect{Tools: []string{"list_bookings"}}}
	if run := RunTaskWithFault(context.Background(), srv, rereader, task, 0, FaultDuplicate); run.DuplicateWrites != 0 {
		t.Fatalf("duplicate writes = %d, want 0 for a read-only tool", run.DuplicateWrites)
	}
}

type readOnlyBookingServer struct{ Server }

func (s readOnlyBookingServer) Tools(ctx context.Context) ([]*sdk.Tool, error) {
	tools, err := s.Server.Tools(ctx)
	for _, t := range tools {
		if t.Name == "list_bookings" {
			t.Annotations = &sdk.ToolAnnotations{ReadOnlyHint: true}
		}
	}
	return tools, err
}

func TestPartialCutsOnARuneBoundary(t *testing.T) {
	if got := firstHalf("日本語です"); got != "日本" {
		t.Fatalf("firstHalf = %q, want whole runes", got)
	}
}

func TestParseFaultsRefusesRepeats(t *testing.T) {
	if _, err := ParseFaults("timeout,timeout"); err == nil {
		t.Fatal("a repeated fault should be refused")
	}
}

func TestUnknownToolAfterALandedCallStillFails(t *testing.T) {
	srv := connectBookingServer(t, true)
	m := &scripted{turns: []Turn{
		{Calls: []ToolCall{{ID: "c1", Name: "book", Args: map[string]any{"slot": "15:00"}}, {ID: "c2", Name: "cancel"}}},
		{Text: "Booked 15:00."},
	}}
	task := Task{Name: "t", Prompt: "p", MaxSteps: 3, Expect: Expect{Tools: []string{"book", "cancel"}}}
	run := RunTaskWithFault(context.Background(), srv, m, task, 0, FaultDuplicate)
	if run.Pass {
		t.Fatal("a call to a tool the server lacks must not pass")
	}
}
