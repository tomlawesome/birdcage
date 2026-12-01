//go:build race

package store

// bRaceScale loosens the wall-clock bounds of the flood tests when the race
// detector slows every statement down.
const bRaceScale = 4

// raceEnabled is true when the race detector is on; the real-disk budget
// tests skip under it (#49, owner 126a) and test:go runs them without -race.
const raceEnabled = true
