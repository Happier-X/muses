package metadata

import (
	"encoding/json"
	"muses/mygo-client/internal/contract"
	"slices"
	"strconv"
	"testing"
)

func TestPlayerEffectsUseShuffledIndices(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		want []contract.PlayerEffect
	}{
		{"next", []contract.PlayerEffect{{Op: "reset"}, {Op: "select", Index: 2}}},
		{"previous", []contract.PlayerEffect{{Op: "reset"}, {Op: "select", Index: 0}}},
		{"queue-play", []contract.PlayerEffect{{Op: "reset"}, {Op: "select", Index: 2}, {Op: "ready"}}},
		{"queue-remove", []contract.PlayerEffect{{Op: "remove", Index: 2}}},
		{"retry", []contract.PlayerEffect{{Op: "clearError"}, {Op: "reset"}, {Op: "select", Index: 2}, {Op: "ready"}}},
	} {
		m := object{"method": "/player/" + tc.cmd, "order": []int{2, 0, 1}, "position": 1, "current": "b"}
		if tc.cmd != "previous" && tc.cmd != "next" {
			m["args"] = object{"songId": "c", "index": 0}
			m["queue"] = []string{"c", "a", "b"}
		}
		if tc.cmd == "retry" {
			m["current"], m["position"] = "c", 2
		}
		got := as[[]contract.PlayerEffect](get(step(t, "playerCommand", m), "effects"))
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s 指向错误的队列位置，得到 %v，预期 %v", tc.cmd, got, tc.want)
		}
	}
}

func TestSkipIndexBoundaries(t *testing.T) {
	order := []any{json.Number("2"), json.Number("0"), json.Number("1")}
	for _, tc := range []struct {
		order                []any
		current, delta, want int
	}{
		{nil, 0, 1, -1},
		{order[:1], 2, 1, 2},
		{order, 9, 1, -1},
		{order, 2, -1, 1},
		{order, 1, 1, 2},
	} {
		if got := skipIndex(tc.order, tc.current, tc.delta); got != tc.want {
			t.Errorf("顺序 %v，当前位置 %d，偏移 %d，得到 %d，预期 %d", tc.order, tc.current, tc.delta, got, tc.want)
		}
	}
}

func BenchmarkPlayerEffects(b *testing.B) {
	order := make([]any, 10000)
	for i := range order {
		order[i] = json.Number(strconv.Itoa(i))
	}
	for _, cmd := range []string{"next", "queue-remove", "toggle"} {
		b.Run(cmd, func(b *testing.B) {
			m := object{"plan": object{"cmd": cmd, "index": 3000}, "position": 7000, "order": order}
			b.ReportAllocs()
			for b.Loop() {
				mediaEffects(m)
			}
		})
	}
}
