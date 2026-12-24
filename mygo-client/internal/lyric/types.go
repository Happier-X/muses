package lyric

import "encoding/json"

type Line struct {
	MS, DurationMS                  int64
	Text, Translation, Romanization string
	AgentID                         string
	Flipped                         bool
	Syllables                       []Word
	RomanizationSyllables           []Word
	Accompaniment                   []Line
}

type Word struct {
	Text        string `json:"text"`
	StartTimeMS int64  `json:"startTimeMs"`
	EndTimeMS   int64  `json:"endTimeMs"`
	Ruby        []Word `json:"ruby,omitempty"`
}

func (l *Line) UnmarshalJSON(data []byte) error {
	type lineFields Line
	wire := struct {
		*lineFields
		TimeMS *int64
	}{lineFields: (*lineFields)(l)}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if wire.TimeMS != nil {
		l.MS = *wire.TimeMS
	}
	return nil
}

func (w Word) Progress(ms int64) float32 {
	if ms < w.StartTimeMS {
		return 0
	}
	if ms >= w.EndTimeMS {
		return 1
	}
	return float32(ms-w.StartTimeMS) / float32(w.EndTimeMS-w.StartTimeMS)
}
