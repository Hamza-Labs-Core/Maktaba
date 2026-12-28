//go:build !integration

package quranmark

// scanEvery is how far apart the passages and verses are that the scans of the whole text try in the
// unit tier, whose tests have a second each. The integration tier tries far more.
const scanEvery = 151
