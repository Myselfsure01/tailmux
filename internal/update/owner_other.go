//go:build !unix

package update

import "errors"

func ownerUID(string) (int, error) { return 0, errors.New("此操作系统不支持") }

func Reexec(string) error { return errors.New("请手动重启") }
