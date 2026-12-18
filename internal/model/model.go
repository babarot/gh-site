// Package model holds the types the packages of gh-site pass to each other:
// what is known of GitHub, without how it was fetched or kept.
package model

// Viewer is the GitHub user gh is logged in as.
type Viewer struct {
	Login string
	Name  string
	// AvatarURL is GitHub's URL of the user's picture. The page shows it
	// through the server, never from GitHub directly.
	AvatarURL string
}
