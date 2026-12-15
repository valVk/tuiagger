package tui

import (
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/storage"
)

type ItemType int

const (
	ItemTag ItemType = iota
	ItemEndpoint
	ItemSavedRequest
	ItemCollection
	// ItemMain is the main spec, listed like a collection next to others.
	ItemMain
)

// listGroup is an expandable row: a tag, a collection (Tag is ""), or a
// collection's folder. The zero value is the main spec.
type listGroup struct{ CollectionID, Tag string }

// FlatListItem is one row of the left panel's flattened tag/endpoint/saved-
// request tree. Matches usePanelNavigation.ts's FlatListItem.
type FlatListItem struct {
	Type ItemType
	ID   string
	// CollectionID is the collection the row is or belongs to, or "".
	CollectionID string
	TagName      string
	Endpoint     *openapi.ParsedEndpoint
	SavedRequest *storage.SavedRequest
	Collection   *storage.Collection
}

func (i FlatListItem) group() listGroup { return listGroup{i.CollectionID, i.TagName} }

// listContent is what the left panel lists: the spec's and custom tags,
// then the collections.
type listContent struct {
	// Main is the title of the row the tags are in, or "" if they are at the
	// top level because there are no collections.
	Main        string
	Tags        []string
	Endpoints   map[listGroup][]openapi.ParsedEndpoint
	Saved       map[listGroup][]storage.SavedRequest
	Collections []storage.Collection
	Folders     map[string][]string // by collection id
}

// rows flattens the content, leaving out what is inside collapsed groups.
func (c listContent) rows(expanded map[listGroup]bool) []FlatListItem {
	var items []FlatListItem
	addSaved := func(group listGroup) {
		for _, sr := range c.Saved[group] {
			items = append(items, FlatListItem{
				Type: ItemSavedRequest, ID: savedItemID(&sr), CollectionID: group.CollectionID, TagName: group.Tag, SavedRequest: &sr,
			})
		}
	}
	addTag := func(id string, group listGroup) {
		items = append(items, FlatListItem{Type: ItemTag, ID: id, CollectionID: group.CollectionID, TagName: group.Tag})
		if !expanded[group] {
			return
		}
		for _, ep := range c.Endpoints[group] {
			items = append(items, FlatListItem{
				Type: ItemEndpoint, ID: endpointItemID(&ep), CollectionID: group.CollectionID, TagName: group.Tag, Endpoint: &ep,
			})
		}
		addSaved(group)
	}
	if c.Main != "" {
		items = append(items, FlatListItem{Type: ItemMain, ID: mainItemID})
	}
	if c.Main == "" || expanded[listGroup{}] {
		for _, tag := range c.Tags {
			addTag("tag-"+tag, listGroup{Tag: tag})
		}
	}
	for _, collection := range c.Collections {
		id := collection.ID
		items = append(items, FlatListItem{Type: ItemCollection, ID: collectionItemID(id), CollectionID: id, Collection: &collection})
		if !expanded[listGroup{CollectionID: id}] {
			continue
		}
		for _, folder := range c.Folders[id] {
			addTag("folder-"+id+"-"+folder, listGroup{id, folder})
		}
		addSaved(listGroup{CollectionID: id})
	}
	return items
}

// matching keeps what matches every term, with all groups that contain a
// match, which are returned as expanded.
func (c listContent) matching(terms []string) (listContent, map[listGroup]bool) {
	out := listContent{Endpoints: map[listGroup][]openapi.ParsedEndpoint{}, Saved: map[listGroup][]storage.SavedRequest{}, Folders: map[string][]string{}}
	expanded := map[listGroup]bool{}
	filter := func(group listGroup, collection string) bool {
		for _, ep := range c.Endpoints[group] {
			if matchesAll(terms, collection, group.Tag, string(ep.Method), ep.Path, ep.Operation.Summary, ep.Operation.OperationID) {
				out.Endpoints[group] = append(out.Endpoints[group], ep)
				expanded[group] = true
			}
		}
		for _, sr := range c.Saved[group] {
			if matchesAll(terms, collection, group.Tag, sr.Method, sr.Path, sr.Name) {
				out.Saved[group] = append(out.Saved[group], sr)
				expanded[group] = true
			}
		}
		return expanded[group]
	}
	for _, tag := range c.Tags {
		if filter(listGroup{Tag: tag}, c.Main) {
			out.Tags = append(out.Tags, tag)
		}
	}
	if len(out.Tags) > 0 || matchesAll(terms, c.Main) {
		out.Main = c.Main
		expanded[listGroup{}] = true
	}
	for _, collection := range c.Collections {
		own := listGroup{CollectionID: collection.ID}
		found := filter(own, collection.Name) || matchesAll(terms, collection.Name)
		for _, folder := range c.Folders[collection.ID] {
			if filter(listGroup{collection.ID, folder}, collection.Name) {
				out.Folders[collection.ID] = append(out.Folders[collection.ID], folder)
				found = true
			}
		}
		if found {
			out.Collections = append(out.Collections, collection)
			expanded[own] = true
		}
	}
	return out, expanded
}

const mainItemID = "main"

func collectionItemID(id string) string { return "collection-" + id }

func endpointItemID(ep *openapi.ParsedEndpoint) string {
	return "endpoint-" + string(ep.Method) + "-" + overridePath(ep)
}

// overridePath is what an endpoint's override is stored under.
func overridePath(ep *openapi.ParsedEndpoint) string {
	return storage.CollectionPath(ep.CollectionID, ep.Path)
}

func savedItemID(sr *storage.SavedRequest) string { return "saved-" + sr.ID }
