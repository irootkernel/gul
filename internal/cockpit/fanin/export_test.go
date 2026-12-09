package fanin

// runningWaitWorkers reports running wait workers per Key for white-box
// single-flight checks. No production hook exposes this count.
func (b *Broker) runningWaitWorkers() map[Key]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	counts := make(map[Key]int)
	for key, node := range b.nodes {
		if node.source.Mode == "wait" && node.running {
			counts[key]++
		}
	}
	return counts
}
