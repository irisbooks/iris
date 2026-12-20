package update

import (
	"fmt"
	"os"
)

// Windows cannot overwrite a running executable. Move it aside first;
// restore it if installing the staged copy fails. A still-running process
// may keep the backup locked until the MCP client restarts.
func replaceExecutable(stage, target string) error {
	backup := target + ".old"
	if err := os.Remove(backup); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(target, backup); err != nil {
		return err
	}
	if err := os.Rename(stage, target); err != nil {
		if restoreErr := os.Rename(backup, target); restoreErr != nil {
			return fmt.Errorf("%w (restore failed: %v; previous executable at %s)", err, restoreErr, backup)
		}
		return err
	}
	_ = os.Remove(backup)
	return nil
}
