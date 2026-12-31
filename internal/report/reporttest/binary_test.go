package reporttest_test

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/report/reporttest"
	"github.com/galax-io/parsec/gatling/simlog"
	"github.com/galax-io/parsec/model"
)

func TestBinaryLog(t *testing.T) {
	t.Parallel()

	rd, err := simlog.NewRunReader(bytes.NewReader(reporttest.BinaryLog(3)))
	if err != nil {
		t.Fatalf("NewRunReader: %v", err)
	}

	type record struct {
		kind    model.ItemKind
		outcome model.Outcome
		user    model.UserEventKind
	}

	got := map[record]int{}

	for {
		item, err := rd.Next()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			t.Fatalf("Next: %v", err)
		}

		read := record{kind: item.Kind}

		switch item.Kind {
		case model.ItemSample:
			read.outcome = item.Sample.Outcome
		case model.ItemGroup:
			read.outcome = item.Group.Outcome
		case model.ItemUser:
			read.user = item.User.Kind
		}

		got[read]++
	}

	want := map[record]int{
		{kind: model.ItemSample, outcome: model.OutcomeSuccess}: 4,
		{kind: model.ItemSample, outcome: model.OutcomeFailure}: 4,
		{kind: model.ItemGroup, outcome: model.OutcomeSuccess}:  3,
		{kind: model.ItemGroup, outcome: model.OutcomeFailure}:  3,
		{kind: model.ItemUser, user: model.UserStart}:           3,
		{kind: model.ItemUser, user: model.UserEnd}:             3,
		{kind: model.ItemError}:                                 3,
	}
	if !maps.Equal(got, want) {
		t.Errorf("BinaryLog(3) holds %v, want %v", got, want)
	}
}
