//go:build race

package index

// raceOn is true under -race: the 100 000-item tests measure heap and speed,
// which the race detector distorts and slows 5 to 10 times, so they skip.
const raceOn = true
