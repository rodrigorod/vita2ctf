package configs

import _ "embed"

// DefaultIconMappingJSON holds the embedded default Vita-to-PSP icon and sound mapping.
//
//go:embed icon_mapping.json
var DefaultIconMappingJSON []byte
