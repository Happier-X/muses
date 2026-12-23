package updater

import (
	"errors"
	"muses/mygo-client/internal/preferences"
	"os"
)

func legacyAutoUpdate(path string) (bool, error) {
	if path == "" {
		return true, nil
	}
	enabled := true
	err := preferences.Read(path, "auto_update_enabled", func(field uint64, _ []byte, flag uint64) error {
		if field == 1 {
			enabled = flag != 0
		}
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	return enabled, err
}
