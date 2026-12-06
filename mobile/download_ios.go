//go:build ios

package mobile

func platformDownload(p Platform) func(string) error { return p.StartDownload }
