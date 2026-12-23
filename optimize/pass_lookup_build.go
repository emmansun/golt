package optimize

import (
	"fmt"

	"github.com/emmansun/golt/internal/doc"
)

func stringArrayValue(values []string) *doc.Array {
	array := doc.NewArraySize(len(values))
	for _, value := range values {
		array.Append(value)
	}
	return array
}

// buildReducedSpec rebuilds the original shift spec with each selected lookup
// node replaced by a node that keeps its placeholder children and writes its
// mapped code to the original writer at the node's original position. Every
// other rule and member order is preserved.
func buildReducedSpec(object *doc.Object, selected map[*doc.Object]*lookupNode) *doc.Object {
	reduced := doc.NewObjectSize(object.Len())
	for _, key := range object.Keys() {
		raw, _ := object.Get(key)
		reduced.Set(key, reduceSpecValue(raw, selected))
	}
	return reduced
}

func reduceSpecValue(raw any, selected map[*doc.Object]*lookupNode) any {
	switch typed := raw.(type) {
	case *doc.Object:
		if node, ok := selected[typed]; ok {
			return buildReducedLookupNode(node)
		}
		return buildReducedSpec(typed, selected)
	default:
		return doc.Clone(raw)
	}
}

func codeSlotPath(node *lookupNode) string {
	return fmt.Sprintf("%s.g%d.r%d", stagingCodesKey, node.groupID, node.slotID)
}

// buildReducedLookupNode writes the placeholder children in their original
// order and then an embedded transpose that reads the node's staged code from
// the scatter input and writes it to the node's original target writer. The
// transpose is a special child, so it runs at the node's original position
// after the placeholders, and it writes nothing when no code was staged.
func buildReducedLookupNode(node *lookupNode) *doc.Object {
	reduced := doc.NewObjectSize(len(node.placeholders) + 1)
	for _, placeholder := range node.placeholders {
		reduced.Set(placeholder.key, placeholder.writer)
	}
	transposeKey := fmt.Sprintf("@(%d,%s)", len(node.sourcePath)+2, codeSlotPath(node))
	reduced.Set(transposeKey, doc.Clone(node.writerRaw))
	return reduced
}

func gatherSlotPath(node *lookupNode) string {
	return fmt.Sprintf("%s.g%d.r%d", stagingLookupKey, node.groupID, node.slotID)
}

type gatherTree struct {
	keys     []string
	children map[string]*gatherTree
	slots    []string
}

func newGatherTree() *gatherTree {
	return &gatherTree{children: make(map[string]*gatherTree)}
}

func (t *gatherTree) add(path []string, slot string) {
	node := t
	for _, key := range path {
		child := node.children[key]
		if child == nil {
			child = newGatherTree()
			node.keys = append(node.keys, key)
			node.children[key] = child
		}
		node = child
	}
	node.slots = append(node.slots, slot)
}

func gatherTreeValue(node *gatherTree) any {
	if len(node.keys) == 0 {
		if len(node.slots) == 1 {
			return node.slots[0]
		}
		return stringArrayValue(node.slots)
	}
	object := doc.NewObjectSize(len(node.keys))
	for _, key := range node.keys {
		object.Set(key, gatherTreeValue(node.children[key]))
	}
	return object
}

// buildGatherDocument copies the whole input document under the staging input
// member with one root "@" write, without walking the input top-level members
// through a wildcard, and gathers every selected source value into its slot.
func buildGatherDocument(nodes []*lookupNode) *doc.Object {
	gather := doc.NewObject()
	gather.Set("@", stagingInputKey)
	tops := make([]string, 0)
	byTop := make(map[string][]*lookupNode)
	trees := make(map[string]*gatherTree)
	for _, node := range nodes {
		top := node.sourcePath[0]
		if _, exists := byTop[top]; !exists {
			tops = append(tops, top)
			trees[top] = newGatherTree()
		}
		byTop[top] = append(byTop[top], node)
		if len(node.sourcePath) > 1 {
			trees[top].add(node.sourcePath[1:], gatherSlotPath(node))
		}
	}
	for _, top := range tops {
		branch := doc.NewObject()
		directSlots := make([]string, 0)
		for _, node := range byTop[top] {
			if len(node.sourcePath) == 1 {
				directSlots = append(directSlots, gatherSlotPath(node))
			}
		}
		if len(directSlots) == 1 {
			branch.Set("@", directSlots[0])
		} else if len(directSlots) > 1 {
			branch.Set("@", stringArrayValue(directSlots))
		}
		for _, key := range trees[top].keys {
			branch.Set(key, gatherTreeValue(trees[top].children[key]))
		}
		gather.Set(top, branch)
	}
	return gather
}

// buildDictionaryDocument duplicates each shared dictionary once and maps
// every gathered slot through the dictionary of its group into the codes
// staging member, using the slot member name as the write key.
func buildDictionaryDocument(groups []*lookupGroup) *doc.Object {
	dictionary := doc.NewObject()
	dictionary.Set("*", "&")
	dictRoot := doc.NewObjectSize(len(groups))
	for _, group := range groups {
		writer := fmt.Sprintf("%s.g%d.&2", stagingCodesKey, group.id)
		matches := doc.NewObject()
		rep := group.rep
		for _, entry := range rep.entries {
			entryObject := doc.NewObject()
			entryObject.Set("#("+escapeLookupHashValue(entry.value)+")", writer)
			matches.Set(escapeLookupLiteralKey(entry.key), entryObject)
		}
		switch rep.fallbackKind {
		case "keep":
			fallback := doc.NewObject()
			fallback.Set("@(1)", writer)
			matches.Set("*", fallback)
		case "default":
			fallback := doc.NewObject()
			fallback.Set("#("+escapeLookupHashValue(rep.fallbackVal)+")", writer)
			matches.Set("*", fallback)
		}
		slots := doc.NewObject()
		slots.Set("*", matches)
		dictRoot.Set(fmt.Sprintf("g%d", group.id), slots)
	}
	dictionary.Set(stagingLookupKey, dictRoot)
	return dictionary
}

// buildScatterDocument applies the reduced original spec over the staged
// input. The embedded transpose nodes read their codes from the scatter input.
func buildScatterDocument(reduced *doc.Object) *doc.Object {
	scatter := doc.NewObject()
	scatter.Set(stagingInputKey, reduced)
	return scatter
}
