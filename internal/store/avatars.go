package store

import (
	"crypto/sha256"
	"slices"
	"strings"
)

// Presets are the default character names in the app's assets/avatars. DefaultAvatar is tied to this length, so it is not extended.
var Presets = []string{"robot", "cat", "dog", "fox", "panda", "penguin", "frog", "rabbit", "bear", "owl"}

// MotionPresets are the G kinds in the app's iconDrafts.ts (moving characters). Selectable only; not used for default assignment.
var MotionPresets = []string{"maltipooG", "mackerelG", "calicoG", "cheeseG", "fluffyG", "beagleG", "shibaG", "corgiG", "jindoG", "pomG", "rabbitG", "penguinG", "catRoundG", "bearG", "puppyG", "pandaG", "frogG", "foxG", "tuxedoG", "dogRoundG", "owlG", "robotG"}

// Pickable reports whether the name is one the user can pick.
func Pickable(name string) bool {
	return slices.Contains(Presets, name) || slices.Contains(MotionPresets, name)
}

// PersonColors are the first-letter color names of person pictures (color:<name>). Must match the app's personColors.
var PersonColors = []string{"blue", "orange", "green", "purple", "pink", "yellow", "teal", "gray"}

// IsPhoto reports whether it is a jpeg/png data URL of at most 200KB. Shared by agent and person pictures.
func IsPhoto(v string) bool {
	return (strings.HasPrefix(v, "data:image/jpeg;base64,") || strings.HasPrefix(v, "data:image/png;base64,")) && len(v) <= 200_000
}

// PersonAvatarOK reports whether the value is acceptable as a person picture. Empty resets to the first-letter default color.
func PersonAvatarOK(v string) bool {
	color, isColor := strings.CutPrefix(v, "color:")
	return v == "" || (isColor && slices.Contains(PersonColors, color)) || IsPhoto(v)
}

// DefaultAvatar fills an empty avatar on upgrade. Kept as is: changing it changes the data fix.
func DefaultAvatar(id string) string {
	sum := sha256.Sum256([]byte(id))
	return "preset:" + Presets[int(sum[0])%len(Presets)]
}

// NewAgentPresets are the app's nine slime colours (SLIME_COLORS order in app/src/lib/slimeColor.ts).
var NewAgentPresets = []string{"owl", "robot", "rabbit", "frog", "fox", "cat", "bear", "penguin", "panda"}

// NewAgentAvatar picks a new agent's colour from its id. The same id always gives the same colour.
func NewAgentAvatar(id string) string {
	sum := sha256.Sum256([]byte(id))
	return "preset:" + NewAgentPresets[int(sum[0])%len(NewAgentPresets)]
}
