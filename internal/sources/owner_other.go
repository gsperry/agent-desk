//go:build !unix

package sources

import "os"

func ownedByMe(os.FileInfo) bool { return true }
