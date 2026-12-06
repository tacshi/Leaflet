//go:build !ios

package mobile

func platformDownload(Platform) func(string) error { return nil }
