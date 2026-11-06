package dashboard

// Settings keys for the stored dashboard backdrop. They are declared here
// rather than in the upload handler because internal/db parses the same row and
// cannot import internal/handlers/dashboard; this package is the one that
// writes them, so the names are owned here and mirrored there.
const (
	backdropURLKey      = "appBackgroundUrl"
	backdropTypeKey     = "appBackgroundType"
	backdropRevisionKey = "appBackgroundRevision"
	backdropPrefsKey    = "appBackgroundPrefs"
)
