package metadata

import (
	"muses/mygo-client/internal/contract"
	"slices"
	"sync"
)

// DataStore 仍由宿主原子写入。调度器只保留任务编号，不持有下载项、歌词或协程。
type downloadSchedule struct {
	pending          []string
	active, starting string
}

type scheduleSessions struct {
	sync.Mutex
	sessions map[string]downloadSchedule
}

var mobileSchedules scheduleSessions

func (s *scheduleSessions) step(m object) contract.QueueScheduleStep {
	s.Lock()
	defer s.Unlock()
	var step contract.QueueScheduleStep
	key := val(m, "session")
	q := s.sessions[key]
	id := val(m, "id")
	switch val(m, "event") {
	case "open", "reset":
		delete(s.sessions, key)
		return step
	case "snapshot":
		step.Scheduled = slices.Clone(q.pending)
		if q.active != "" && !slices.Contains(step.Scheduled, q.active) {
			step.Scheduled = append(step.Scheduled, q.active)
		}
		return step
	case "add":
		q.pending = MergeDownloadStarts(q.pending, scheduleIDs(m, "requested"), q.starting)
		step.Launch = len(q.pending) > 0 && m["running"] != true
	case "pause":
		q.pending, step.Cancel = PauseDownloads(q.pending, q.active, id)
	case "begun":
		if q.starting == id {
			q.starting = ""
		}
	case "next":
		positions := make(map[string]int, len(list(m, "ids")))
		for i, v := range list(m, "ids") {
			status := contract.DownloadStatus(val(at(m, i, "statuses")))
			if !status.Active() && status != "COMPLETED" {
				positions[val(v)] = i
			}
		}
		_, q.active, q.pending = NextDownload(q.pending, positions)
		q.starting = q.active
		if q.active == "" {
			step.Stop = m["uploading"] != true
		} else {
			step.FileId = new(q.active)
		}
	}
	if len(q.pending) == 0 && q.active == "" {
		delete(s.sessions, key)
	} else {
		if s.sessions == nil {
			s.sessions = make(map[string]downloadSchedule)
		}
		s.sessions[key] = q
	}
	return step
}
