package report

import (
	"errors"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/galax-io/galaxio-cli/internal/report/reporttest"
	"github.com/galax-io/parsec/model"
)

func TestSourceScanTree(t *testing.T) {
	items := []model.Item{
		{Kind: model.ItemSample, Sample: model.Sample{
			Groups: []string{"outer", "inner"}, Name: "ok", Start: time.UnixMilli(1000),
			Duration: model.Some(10 * time.Millisecond), Outcome: model.OutcomeSuccess,
		}},
		{Kind: model.ItemSample, Sample: model.Sample{
			Groups: []string{"outer"}, Name: "failed", Start: time.UnixMilli(1020),
			Duration: model.Some(20 * time.Millisecond), Outcome: model.OutcomeFailure,
		}},
	}
	source := &Source{Reader: reporttest.Items(model.Run{}, nil, items...)}
	tree, err := source.ScanTree(t.Context(), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if tree.Summary.Tally.Requests != 2 || len(tree.Nodes) != 4 {
		t.Fatalf("tree = %d requests, %d nodes", tree.Summary.Tally.Requests, len(tree.Nodes))
	}

	position := model.NewSamplePosition([]string{"outer", "inner"}, "ok")
	node, ok := tree.Node(position)
	if !ok {
		t.Fatalf("tree has no node for %s", position)
	}
	view, err := node.Export(tree.Summary.Tally.Bounds)
	if err != nil {
		t.Fatal(err)
	}
	if view.Columns[0].Count != 1 || view.Columns[1].Count != 1 || view.Columns[2].Count != 0 {
		t.Fatalf("node counts = %+v", view.Columns)
	}

	if _, err := source.ScanTree(t.Context(), DefaultOptions()); !errors.Is(err, ErrSpent) {
		t.Fatalf("second ScanTree = %v, want ErrSpent", err)
	}
}

func TestSourceScanTreeRejectsMissingTiming(t *testing.T) {
	item := model.Item{Kind: model.ItemSample, Sample: model.Sample{
		Name: "unfinished", Start: time.UnixMilli(1000), Outcome: model.OutcomeSuccess,
	}}
	source := &Source{Reader: reporttest.Items(model.Run{}, nil, item)}
	if _, err := source.ScanTree(t.Context(), DefaultOptions()); err == nil {
		t.Fatal("ScanTree accepted a populated request without timing")
	}
}

// TestSourceScanTreeGroupDurations holds a group to Gatling's two durations: its
// response times are cumulated over its requests, and its band is of wall time.
func TestSourceScanTreeGroupDurations(t *testing.T) {
	item := model.Item{Kind: model.ItemGroup, Group: model.GroupSample{
		Groups: []string{"checkout"}, Start: time.UnixMilli(1000),
		Duration: model.Some(900 * time.Millisecond), CumulatedDuration: model.Some(100 * time.Millisecond),
		Outcome: model.OutcomeSuccess,
	}}
	source := &Source{Reader: reporttest.Items(model.Run{}, nil, item)}
	tree, err := source.ScanTree(t.Context(), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}

	position := model.NewGroupPosition([]string{"checkout"})
	node, ok := tree.Node(position)
	if !ok {
		t.Fatalf("tree has no node for %s", position)
	}
	view, err := node.Export(tree.Summary.Tally.Bounds)
	if err != nil {
		t.Fatal(err)
	}
	if got := view.Columns[1].Max; got != 100 {
		t.Errorf("group maximum = %d ms, want the cumulated 100", got)
	}
	want := [4]ExportBand{1: {Count: 1, Percentage: 100}}
	if view.Bands != want {
		t.Errorf("group bands = %+v, want the wall time of 900 ms in the second: %+v", view.Bands, want)
	}
}

// maxHeapPerName is the most live heap a tree may hold for a name requested
// once. It is several times what the node, its position and its map entry take,
// and a fraction of one t-digest, which reserves over 20 KiB when it is created.
const maxHeapPerName = 4 << 10

// TestSourceScanTreeMemoryPerName holds an export of a run that names every
// request differently, as one with an id in its URL does, to a cost per name
// that is not the cost of a digest. It is not parallel, so that no other test
// allocates between the two measurements of the heap.
func TestSourceScanTreeMemoryPerName(t *testing.T) {
	const names = 2000

	for _, perName := range []int{1, maxPending} {
		t.Run(strconv.Itoa(perName), func(t *testing.T) {
			source := &Source{Reader: &namedRequests{n: names * perName, distinct: true, perName: perName}}

			var before, after runtime.MemStats

			runtime.GC()
			runtime.ReadMemStats(&before)

			tree, err := source.ScanTree(t.Context(), DefaultOptions())
			if err != nil {
				t.Fatal(err)
			}

			runtime.GC()
			runtime.ReadMemStats(&after)

			if len(tree.Nodes) != names {
				t.Fatalf("tree holds %d nodes, want %d", len(tree.Nodes), names)
			}

			held := (int64(after.HeapAlloc) - int64(before.HeapAlloc)) / names
			t.Logf("live heap per name: %d bytes", held)
			if held > maxHeapPerName {
				t.Errorf("a name requested %d times holds %d bytes, over the limit of %d", perName, held, maxHeapPerName)
			}
		})
	}
}
