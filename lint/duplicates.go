package lint

import (
	"sort"
)

func (l *linter) finish() {
	l.buildDuplicates()
	l.buildLargest()
}

func kindRank(kind string) int {
	switch kind {
	case DuplicateExact:
		return 0
	case DuplicateTemplate:
		return 1
	default:
		return 2
	}
}

func (l *linter) buildDuplicates() {
	candidates := make([]nodeInfo, 0, len(l.nodes))
	for _, node := range l.nodes {
		if node.exactSize < l.minDuplicateBytes {
			continue
		}
		candidates = append(candidates, node)
	}

	// A subtree that is a copy of another subtree has all of its own subtrees
	// duplicated too. Report the largest copy and skip the descendants, which
	// would otherwise bury the report under every nested rule and dictionary
	// entry.
	covered := make(map[locationKey]bool)
	byExact := make(map[string][]nodeInfo)
	for _, node := range candidates {
		byExact[node.exactHash] = append(byExact[node.exactHash], node)
	}
	for _, group := range byExact {
		if len(group) < 2 {
			continue
		}
		for _, member := range group {
			covered[locationKey{Source: member.loc.Source, Path: member.loc.Path}] = true
		}
	}

	kept := make([]nodeInfo, 0, len(candidates))
	for _, node := range candidates {
		descendant := false
		for _, ancestor := range node.ancestors {
			if covered[locationKey{Source: node.loc.Source, Path: ancestor}] {
				descendant = true
				break
			}
		}
		if !descendant {
			kept = append(kept, node)
		}
	}

	duplicates := make([]Duplicate, 0)

	exactGroups := make(map[string][]nodeInfo)
	for _, node := range kept {
		exactGroups[node.exactHash] = append(exactGroups[node.exactHash], node)
	}
	for hash, group := range exactGroups {
		if len(group) < 2 {
			continue
		}
		duplicates = append(duplicates, l.makeDuplicate(DuplicateExact, hash, group))
	}

	templateGroups := make(map[string][]nodeInfo)
	for _, node := range kept {
		templateGroups[node.templateHash] = append(templateGroups[node.templateHash], node)
	}
	for hash, group := range templateGroups {
		representatives := make([]nodeInfo, 0, len(group))
		seenExact := make(map[string]bool, len(group))
		for _, member := range group {
			if seenExact[member.exactHash] {
				continue
			}
			seenExact[member.exactHash] = true
			representatives = append(representatives, member)
		}
		if len(representatives) < 2 {
			continue
		}
		duplicates = append(duplicates, l.makeDuplicate(DuplicateTemplate, hash, representatives))
	}

	structureGroups := make(map[string][]nodeInfo)
	for _, node := range kept {
		structureGroups[node.structureHash] = append(structureGroups[node.structureHash], node)
	}
	for hash, group := range structureGroups {
		representatives := make([]nodeInfo, 0, len(group))
		seenTemplate := make(map[string]bool, len(group))
		for _, member := range group {
			if seenTemplate[member.templateHash] {
				continue
			}
			seenTemplate[member.templateHash] = true
			representatives = append(representatives, member)
		}
		if len(representatives) < 2 {
			continue
		}
		duplicates = append(duplicates, l.makeDuplicate(DuplicateStructure, hash, representatives))
	}

	sort.SliceStable(duplicates, func(i, j int) bool {
		left, right := duplicates[i], duplicates[j]
		if left.Size != right.Size {
			return left.Size > right.Size
		}
		if left.Kind != right.Kind {
			return kindRank(left.Kind) < kindRank(right.Kind)
		}
		if left.Hash != right.Hash {
			return left.Hash < right.Hash
		}
		return left.Paths[0].String() < right.Paths[0].String()
	})
	l.report.Duplicates = duplicates
}

func (l *linter) makeDuplicate(kind, hash string, members []nodeInfo) Duplicate {
	paths := make([]Location, len(members))
	intentional := l.intentionalHashes[hash]
	allMarked := true
	for index, member := range members {
		paths[index] = member.loc
		if !member.intentional {
			allMarked = false
		}
	}
	if !intentional && allMarked {
		intentional = true
	}
	if !intentional {
		intentional = true
		for _, member := range members {
			if !l.intentionalHashes[member.exactHash] {
				intentional = false
				break
			}
		}
	}
	return Duplicate{
		Kind:        kind,
		Hash:        hash,
		Size:        members[0].exactSize,
		Paths:       paths,
		Intentional: intentional,
	}
}

type sizedEntry struct {
	entry SizeEntry
	order int
}

func (l *linter) buildLargest() {
	entries := make([]sizedEntry, 0, len(l.nodes))
	for _, node := range l.nodes {
		if node.loc.Path == "$" {
			continue
		}
		entries = append(entries, sizedEntry{
			entry: SizeEntry{
				Source: node.loc.Source,
				Path:   node.loc.Path,
				Bytes:  node.fullSize,
			},
			order: node.order,
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].entry.Bytes != entries[j].entry.Bytes {
			return entries[i].entry.Bytes > entries[j].entry.Bytes
		}
		return entries[i].order < entries[j].order
	})
	limit := l.topSizes
	if limit > len(entries) {
		limit = len(entries)
	}
	largest := make([]SizeEntry, 0, limit)
	for index := 0; index < limit; index++ {
		largest = append(largest, entries[index].entry)
	}
	l.report.Largest = largest
}
