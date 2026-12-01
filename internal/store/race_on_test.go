//go:build race

package store

// bRaceScale loosens the wall-clock bounds of the flood tests when the race
// detector slows every statement down.
const bRaceScale = 4
