package records

import (
	"fmt"
	"os"
	"strings"
	"time"
)

func CheckLog(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("not a regular log: %s", path)
	}
	return nil
}

func Append(path, message string, now time.Time) error {
	if err := CheckLog(path); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	prefix := ""
	if info.Size() > 0 {
		var last [1]byte
		if _, err := f.ReadAt(last[:], info.Size()-1); err != nil {
			return err
		}
		if last[0] != '\n' {
			prefix = "\n"
		}
	}
	_, err = f.WriteString(prefix + now.UTC().Format(time.RFC3339) + "\t" + strings.ReplaceAll(message, "\n", "\n\t") + "\n")
	return err
}
