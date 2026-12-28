package connector

import "github.com/antonbier/DreamHub/backend/internal/settings"

// The one place that says what may be used for a title's picture and text. Every caller asks these functions
// with the setting values it has; none repeats the rule. They fail closed: a caller that could not read the
// settings does not call them with a guess, it refuses (see SettingsUnreadable).
//
//	picture from TMDB's image server, not stored yet:  PicturesOn
//	a picture or text from a plugin on this receiver:  PluginDataOn (and the box must be the local one)
//	a title lookup, ratings and overviews from TMDB:   EnrichOn (the key is separate)

// PicturesOn reports whether a picture that is not on the box may be
// fetched from TMDB's image server. Only the picture switch decides: a key
// alone never turns it on and none is needed; "auto" (the default) is on
// unless the person switched enrichment off, so a choice made before stays.
func PicturesOn(v settings.Values) bool {
	switch v.String(KeyTMDBPictures) {
	case "on":
		return true
	case "off":
		return false
	}
	return v.Bool(KeyTMDBEnrich)
}

// PluginDataOn reports whether data of other plugins on this receiver may be used.
func PluginDataOn(v settings.Values) bool { return v.Bool(KeyLibraryPluginData) }

// EnrichOn reports whether ratings, overviews and title lookups from TMDB may be used (it needs a key too).
func EnrichOn(v settings.Values) bool { return v.Bool(KeyTMDBEnrich) }

// TMDBPicturesOn is PicturesOn under its first name.
func TMDBPicturesOn(v settings.Values) bool { return PicturesOn(v) }
