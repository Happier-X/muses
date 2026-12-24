package metadata

import (
	"muses/mygo-client/internal/syncpolicy"
	"reflect"
	"regexp"
	"slices"
)

var baselineID = regexp.MustCompile(`^[0-9a-f]{64}$`)

func syncPlan(m object) any {
	switch m["cmd"] {
	case "save":
		if m["hasPassword"] != true && (val(m, "previous", "url") != val(m, "config", "url") || val(m, "previous", "username") != val(m, "config", "username")) {
			return nil
		}
		return object{"reset": !reflect.DeepEqual(m["previous"], m["config"])}
	case "apply":
		hash := val(m, "baseline")
		if !baselineID.MatchString(hash) {
			return nil
		}
		plan := object{"key": "webdav_sync_baseline_" + hash}
		if get(m, "selection", "preferences") == true {
			plan["keys"] = syncpolicy.Keys
		}
		if get(m, "selection", "sources") == true {
			ids := []string{}
			for _, id := range list(m, "scripts") {
				if !syncpolicy.ScriptID.MatchString(val(id)) {
					return nil
				}
				if !slices.Contains(list(m, "builtins"), id) {
					ids = append(ids, val(id))
				}
			}
			plan["scripts"] = ids
		}
		return plan
	case "typed":
		current := object{}
		for _, kind := range []string{"strings", "flags"} {
			for k, v := range obj(m, kind) {
				current[k] = v
			}
		}
		m["current"], m["cmd"] = current, "preferences"
		patch := syncPlan(m).(object)
		texts, flags := object{}, object{}
		for k, v := range patch {
			switch v.(type) {
			case string:
				texts[k] = v
			case bool:
				flags[k] = v
			}
		}
		return object{"strings": texts, "flags": flags}
	case "preferences":
		patch := object{}
		for k, v := range obj(m, "values") {
			if syncpolicy.Valid(k, v) && reflect.DeepEqual(get(m, "current", k), get(m, "before", k)) {
				patch[k] = v
			}
		}
		return patch
	}
	return nil
}
