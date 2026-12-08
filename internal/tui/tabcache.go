package tui

type tabCaches struct {
	// The widths of the rows of each tab, kept between frames and keyed by tab.
	widths map[tabKey]gridWidths
	// The head of the result of each tab, kept for the same reason and keyed the same way.
	head map[tabKey]gridHead
	// The faults the scanner found in the buffer of each tab, kept because reading them
	// tokenizes the buffer and checks the catalog, and the frame reads them for the fault
	// row, the marks over the text and the gutter.
	faults map[tabKey]editorFaults
	// The tokens of the buffer of each tab, kept because every frame colours the statement
	// and tokenizing the whole buffer is the most expensive thing the pane does.
	tokens map[tabKey]editorTokens
}

func (caches *tabCaches) readWidths(key tabKey) (gridWidths, bool) {
	held, found := caches.widths[key]
	return held, found
}

func (caches *tabCaches) keepWidths(key tabKey, held gridWidths) {
	caches.widths = keepInTabCache(caches.widths, key, held)
}

func (caches *tabCaches) readHead(key tabKey) (gridHead, bool) {
	held, found := caches.head[key]
	return held, found
}

func (caches *tabCaches) keepHead(key tabKey, held gridHead) {
	caches.head = keepInTabCache(caches.head, key, held)
}

func (caches *tabCaches) readFaults(key tabKey) (editorFaults, bool) {
	held, found := caches.faults[key]
	return held, found
}

func (caches *tabCaches) keepFaults(key tabKey, held editorFaults) {
	caches.faults = keepInTabCache(caches.faults, key, held)
}

func (caches *tabCaches) readTokens(key tabKey) (editorTokens, bool) {
	held, found := caches.tokens[key]
	return held, found
}

func (caches *tabCaches) keepTokens(key tabKey, held editorTokens) {
	caches.tokens = keepInTabCache(caches.tokens, key, held)
}

func (caches *tabCaches) forgetClosed(open func(key tabKey) bool) {
	forgetClosedInTabCache(caches.widths, open)
	forgetClosedInTabCache(caches.head, open)
	forgetClosedInTabCache(caches.faults, open)
	forgetClosedInTabCache(caches.tokens, open)
}

func keepInTabCache[T any](held map[tabKey]T, key tabKey, value T) map[tabKey]T {
	if held == nil {
		held = map[tabKey]T{}
	}
	held[key] = value
	return held
}

func forgetClosedInTabCache[T any](held map[tabKey]T, open func(key tabKey) bool) {
	for key := range held {
		if !open(key) {
			delete(held, key)
		}
	}
}
