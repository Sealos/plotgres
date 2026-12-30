package pictures

import (
	"cmp"
	"math"
	"slices"
)

// This file decides where the parts of a Sankey diagram go, as web/src/charts/flowLayout.ts does for the web app.
// web/src/charts/pictureCases.json has examples that the tests of both check. A product is converted before it is added to
// something: otherwise some processors round once instead of twice, and get other last digits than a browser.

// Flow leads from one node to another. Nodes are numbers from 0 on.
type Flow struct {
	From, To int
	// Value is above zero.
	Value float64
	// Back is whether it closes a circle, see MarkFlowsBack.
	Back bool
}

// MarkFlowsBack finds the flows that close a circle. Without them, no path comes back to where it began. The search starts where nothing flows
// in, and follows the flows in their order.
func MarkFlowsBack(count int, flows []Flow) {
	leaving, hasInflow := make([][]int, count), make([]bool, count)
	for i, f := range flows {
		leaving[f.From] = append(leaving[f.From], i)
		hasInflow[f.To] = true
	}
	var starts, others []int
	for node, has := range hasInflow {
		if has {
			others = append(others, node)
		} else {
			starts = append(starts, node)
		}
	}
	const open, done = 1, 2
	states := make([]int, count)
	type step struct{ node, next int }
	for _, start := range append(starts, others...) {
		if states[start] != 0 {
			continue
		}
		states[start] = open
		path := []step{{start, 0}}
		for len(path) > 0 {
			top := &path[len(path)-1]
			if top.next == len(leaving[top.node]) {
				states[top.node] = done
				path = path[:len(path)-1]
				continue
			}
			index := leaving[top.node][top.next]
			top.next++
			switch to := flows[index].To; states[to] {
			case open:
				flows[index].Back = true
			case 0:
				states[to] = open
				path = append(path, step{to, 0})
			}
		}
	}
}

// layersOf returns how many flows the longest path to each node has.
func layersOf(count int, flows []Flow) []int {
	layers, missing, next := make([]int, count), make([]int, count), make([][]int, count)
	for _, f := range flows {
		if !f.Back {
			missing[f.To]++
			next[f.From] = append(next[f.From], f.To)
		}
	}
	var ready []int
	for node := range count {
		if missing[node] == 0 {
			ready = append(ready, node)
		}
	}
	for i := 0; i < len(ready); i++ { // It grows on the way.
		for _, to := range next[ready[i]] {
			layers[to] = max(layers[to], layers[ready[i]]+1)
			if missing[to]--; missing[to] == 0 {
				ready = append(ready, to)
			}
		}
	}
	return layers
}

const orderRounds, placeRounds = 8, 6

type neighbour struct {
	node  int
	value float64
}

func neighboursOf(count int, flows []Flow) (before, after [][]neighbour) {
	before, after = make([][]neighbour, count), make([][]neighbour, count)
	for _, f := range flows {
		if !f.Back {
			before[f.To] = append(before[f.To], neighbour{f.From, f.Value})
			after[f.From] = append(after[f.From], neighbour{f.To, f.Value})
		}
	}
	return before, after
}

// middleOf is the average of the neighbours by the size of their flows, or own without any.
func middleOf(neighbours []neighbour, at []float64, own float64) float64 {
	sum, total := 0.0, 0.0
	for _, n := range neighbours {
		sum += float64(n.value * at[n.node])
		total += n.value
	}
	if total > 0 {
		return sum / total
	}
	return own
}

// inTurn calls a function for the layers from the second one to the last, or in the next round back from the last but one.
func inTurn(layers [][]int, round int, do func(layer []int)) {
	if round%2 == 0 {
		for _, layer := range layers[1:] {
			do(layer)
		}
		return
	}
	for i := len(layers) - 2; i >= 0; i-- {
		do(layers[i])
	}
}

// OrderFlows returns the nodes of each layer from top to bottom, so that few flows cross.
func OrderFlows(count int, flows []Flow) [][]int {
	var layers [][]int
	for node, layer := range layersOf(count, flows) {
		for len(layers) <= layer {
			layers = append(layers, nil)
		}
		layers[layer] = append(layers[layer], node)
	}
	before, after := neighboursOf(count, flows)
	at := make([]float64, count)
	note := func(layer []int) {
		for i, node := range layer {
			at[node] = (float64(i) + 0.5) / float64(len(layer))
		}
	}
	for _, layer := range layers {
		note(layer)
	}
	for round := range orderRounds {
		neighbours := before
		if round%2 == 1 {
			neighbours = after
		}
		inTurn(layers, round, func(layer []int) {
			ranks := map[int]float64{}
			for _, node := range layer { // Rounded, so that the last digits of a sum never decide.
				ranks[node] = math.Round(float64(middleOf(neighbours[node], at, at[node]) * 1e6))
			}
			slices.SortStableFunc(layer, func(a, b int) int { return cmp.Compare(ranks[a], ranks[b]) })
			note(layer)
		})
	}
	return layers
}

// PlacedNode is where a node is, and PlacedFlow where a flow leaves one and arrives at another: its upper edge at both.
type (
	PlacedNode struct {
		Layer       int
		Top, Height float64
	}
	PlacedFlow struct{ FromTop, ToTop, Height float64 }
)

// upToOne returns the flows with values up to 1, so that a height divided by them is a number even where all of them are tiny.
func upToOne(flows []Flow) []Flow {
	largest := 0.0
	for _, f := range flows {
		largest = max(largest, f.Value)
	}
	if largest <= 0 {
		return flows
	}
	flows = slices.Clone(flows)
	for i := range flows {
		flows[i].Value /= largest
	}
	return flows
}

// PlaceFlows places everything between 0 and the height, with at least this gap between two nodes of a layer.
func PlaceFlows(count int, flows []Flow, layers [][]int, height, gap float64) ([]PlacedNode, []PlacedFlow) {
	flows = upToOne(flows)
	incoming, outgoing := make([]float64, count), make([]float64, count)
	for _, f := range flows {
		outgoing[f.From] += f.Value
		incoming[f.To] += f.Value
	}
	sizes := make([]float64, count)
	for node := range sizes {
		sizes[node] = max(incoming[node], outgoing[node])
	}
	sumOf := func(layer []int) (sum float64) {
		for _, node := range layer {
			sum += sizes[node]
		}
		return sum
	}
	gaps := func(layer []int) float64 { return float64(float64(len(layer)-1) * gap) }
	scale := math.Inf(1)
	for _, layer := range layers {
		scale = min(scale, (height-gaps(layer))/sumOf(layer))
	}
	scale = max(scale, 0)
	heights, middles := make([]float64, count), make([]float64, count)
	for node := range heights {
		heights[node] = float64(sizes[node] * scale)
	}
	// settle moves the nodes of a layer to where they want to be, as far as their order, the gap and the ends allow it.
	settle := func(layer []int, wanted []float64) {
		tops, end := make([]float64, len(layer)), 0.0
		for i, node := range layer {
			tops[i] = max(wanted[i]-heights[node]/2, end)
			end = tops[i] + heights[node] + gap
		}
		limit := height
		for i := len(layer) - 1; i >= 0; i-- {
			own := heights[layer[i]]
			top := min(tops[i], limit-own)
			middles[layer[i]] = top + own/2
			limit = top - gap
		}
	}
	for _, layer := range layers {
		top := (height - float64(sumOf(layer)*scale) - gaps(layer)) / 2
		wanted := make([]float64, len(layer))
		for i, node := range layer {
			wanted[i] = top + heights[node]/2
			top += heights[node] + gap
		}
		settle(layer, wanted)
	}
	before, after := neighboursOf(count, flows)
	for round := range placeRounds {
		neighbours := before
		if round%2 == 1 {
			neighbours = after
		}
		inTurn(layers, round, func(layer []int) {
			wanted := make([]float64, len(layer))
			for i, node := range layer {
				wanted[i] = middleOf(neighbours[node], middles, middles[node])
			}
			settle(layer, wanted)
		})
	}
	nodes := make([]PlacedNode, count)
	for i, layer := range layers {
		for _, node := range layer {
			nodes[node] = PlacedNode{i, middles[node] - heights[node]/2, heights[node]}
		}
	}
	return nodes, placeEnds(flows, nodes, middles, scale)
}

// placeEnds puts the flows at each side of a node below each other, in the order of where they go. Those that go back are the lowest.
func placeEnds(flows []Flow, nodes []PlacedNode, middles []float64, scale float64) []PlacedFlow {
	placed, order := make([]PlacedFlow, len(flows)), make([]int, len(flows))
	for i, f := range flows {
		placed[i].Height, order[i] = float64(f.Value*scale), i
	}
	stack := func(own, other func(Flow) int, end func(*PlacedFlow) *float64) {
		used, sorted := make([]float64, len(nodes)), slices.Clone(order)
		for i, node := range nodes {
			used[i] = node.Top
		}
		slices.SortStableFunc(sorted, func(a, b int) int {
			if flows[a].Back != flows[b].Back {
				if flows[b].Back {
					return -1
				}
				return 1
			}
			return cmp.Compare(middles[other(flows[a])], middles[other(flows[b])])
		})
		for _, i := range sorted {
			node := own(flows[i])
			*end(&placed[i]) = used[node]
			used[node] += placed[i].Height
		}
	}
	from, to := func(f Flow) int { return f.From }, func(f Flow) int { return f.To }
	stack(from, to, func(p *PlacedFlow) *float64 { return &p.FromTop })
	stack(to, from, func(p *PlacedFlow) *float64 { return &p.ToTop })
	return placed
}
