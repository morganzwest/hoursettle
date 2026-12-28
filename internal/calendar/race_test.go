//go:build race

package calendar

// The race detector makes this work several times slower, and more so on a busy
// computer, so the limits are longer with it. Without it they are the real ones.
func init() {
	slower = 5
	thinking *= slower
}
