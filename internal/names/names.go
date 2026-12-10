// Package names gives anonymous readers a display name like "Silver Hare".
package names

import "hash/fnv"

var adjectives = []string{
	"Silver", "Quiet", "Amber", "Ashen", "Bright", "Copper", "Dusky", "Ember",
	"Frosted", "Gilded", "Grey", "Hollow", "Ivory", "Jade", "Lantern", "Misty",
	"Moonlit", "Night", "Pale", "Rain", "Russet", "Sable", "Slate", "Smoky",
	"Still", "Storm", "Tawny", "Velvet", "Willow", "Winter",
}

var animals = []string{
	"Hare", "Owl", "Fox", "Heron", "Badger", "Raven", "Stag", "Otter",
	"Wren", "Moth", "Lynx", "Crane", "Marten", "Newt", "Kestrel", "Toad",
	"Swift", "Vole", "Adder", "Magpie", "Hart", "Ferret", "Lark", "Stoat",
	"Rook", "Seal", "Finch", "Weasel", "Hound", "Bat",
}

// For gives the name for a reader key: the same key always gets the same
// name, so a returning reader keeps theirs with nothing stored.
func For(key string) string {
	h := fnv.New64a()
	h.Write([]byte(key))
	n := h.Sum64()
	return adjectives[n%uint64(len(adjectives))] + " " + animals[(n/uint64(len(adjectives)))%uint64(len(animals))]
}
