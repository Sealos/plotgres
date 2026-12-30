package pictures

import (
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"

	"github.com/Sealos/plotgres/internal/testrace"
)

// check says what is wrong with where the parts of a diagram are.
func check(t *testing.T, name string, count int, flows []Flow) [][]int {
	t.Helper()
	const gap = 4.0
	MarkFlowsBack(count, flows)
	layers := OrderFlows(count, flows)
	most := 0
	for _, layer := range layers {
		most = max(most, len(layer))
	}
	height := float64(most)*2*gap + 100
	nodes, ends := PlaceFlows(count, flows, layers, height, gap)
	const near = 1e-6
	for _, layer := range layers {
		end := -gap
		for _, node := range layer {
			if nodes[node].Top < end+gap-near {
				t.Fatalf("%s: node %d is too close to the one above", name, node)
			}
			end = nodes[node].Top + nodes[node].Height
		}
		if end > height+near {
			t.Fatalf("%s: a layer ends at %v of %v", name, end, height)
		}
	}
	in, out := make([]float64, count), make([]float64, count)
	for i, f := range flows {
		from, to := nodes[f.From], nodes[f.To]
		if !f.Back && from.Layer >= to.Layer {
			t.Fatalf("%s: a flow leads from layer %d to %d", name, from.Layer, to.Layer)
		}
		if ends[i].FromTop < from.Top-near || ends[i].FromTop+ends[i].Height > from.Top+from.Height+near || ends[i].ToTop < to.Top-near || ends[i].ToTop+ends[i].Height > to.Top+to.Height+near {
			t.Fatalf("%s: flow %d is not within its nodes", name, i)
		}
		out[f.From] += ends[i].Height
		in[f.To] += ends[i].Height
	}
	for node := range nodes {
		if math.Abs(max(in[node], out[node])-nodes[node].Height) > near {
			t.Fatalf("%s: node %d is %v high, and its flows %v and %v", name, node, nodes[node].Height, in[node], out[node])
		}
	}
	return layers
}

func countBack(flows []Flow) (count int) {
	for _, f := range flows {
		if f.Back {
			count++
		}
	}
	return count
}

func TestFlowsKeepTheRules(t *testing.T) {
	one := []Flow{{From: 0, To: 1, Value: 5}}
	check(t, "one flow", 2, one)
	mutual := []Flow{{From: 0, To: 1, Value: 5}, {From: 1, To: 0, Value: 2}}
	check(t, "two that lead to each other", 2, mutual)
	self := []Flow{{From: 0, To: 0, Value: 1}, {From: 0, To: 1, Value: 1}}
	check(t, "one that leads to itself", 2, self)
	if countBack(one) != 0 || countBack(mutual) != 1 || !mutual[1].Back || !self[0].Back || self[1].Back {
		t.Errorf("%v %v %v", one, mutual, self)
	}
	for _, size := range []float64{1e-310, 1e308} {
		check(t, "very small or large flows", 3, []Flow{{From: 0, To: 1, Value: size}, {From: 1, To: 2, Value: size}, {From: 0, To: 2, Value: size}})
	}
	chain := make([]Flow, 999)
	for i := range chain {
		chain[i] = Flow{From: i, To: i + 1, Value: float64(1 + i%7)}
	}
	if layers := check(t, "a chain", 1000, chain); len(layers) != 1000 {
		t.Errorf("a chain has %d layers", len(layers))
	}
	chain = append(chain, Flow{From: 999, To: 0, Value: 1})
	if check(t, "a circle", 1000, chain); countBack(chain) != 1 {
		t.Errorf("%d flows close a circle", countBack(chain))
	}
	var complete []Flow
	for from := range 14 {
		for to := range 14 {
			if from != to {
				complete = append(complete, Flow{From: from, To: to, Value: float64(from + to)})
			}
		}
	}
	if check(t, "a complete graph", 14, complete); countBack(complete) != 14*13/2 {
		t.Errorf("%d flows of a complete graph go back", countBack(complete))
	}
	random := rand.New(rand.NewPCG(1, 2)) // Always the same ones.
	for range 20 {
		flows := make([]Flow, 1000)
		for i := range flows {
			flows[i] = Flow{From: random.IntN(80), To: random.IntN(80), Value: random.Float64()*1000 + 0.001}
		}
		again := slices.Clone(flows)
		if first, second := check(t, "random flows", 80, flows), check(t, "random flows", 80, again); !slices.EqualFunc(first, second, slices.Equal[[]int]) {
			t.Fatal("the same flows have two pictures")
		}
	}
}

func TestSankeyDiagrams(t *testing.T) {
	testrace.SkipDrawing(t)
	diagram := func(names []string, flows ...Flow) Sankey {
		MarkFlowsBack(len(names), flows)
		s := Sankey{Flows: flows}
		for i, name := range names {
			s.Nodes = append(s.Nodes, Node{Name: name, Text: strconv.Itoa(100 * (i + 1)), Color: (i + 1) % 9})
		}
		return s
	}
	drawn(t, "sankey", diagram([]string{"Search engine", "Newsletter", "Home", "Product", "Left", "Paid"},
		Flow{From: 0, To: 2, Value: 42}, Flow{From: 0, To: 3, Value: 31}, Flow{From: 1, To: 3, Value: 19}, Flow{From: 2, To: 3, Value: 29}, Flow{From: 2, To: 4, Value: 13}, Flow{From: 3, To: 4, Value: 43}, Flow{From: 3, To: 5, Value: 36}))
	drawn(t, "sankey-back", diagram([]string{"Cart", "Payment by a very long method that nobody can read", "Done", "NULL"},
		Flow{From: 3, To: 0, Value: 9}, Flow{From: 0, To: 1, Value: 12}, Flow{From: 1, To: 0, Value: 3}, Flow{From: 1, To: 2, Value: 8}, Flow{From: 2, To: 0, Value: 1.2}))
	many := diagram(names(31))
	for i := range 30 {
		many.Flows = append(many.Flows, Flow{From: 0, To: i + 1, Value: float64(40 - i)})
	}
	drawn(t, "sankey-many", many)
	chain := diagram(names(9))
	for i := range 8 {
		chain.Flows = append(chain.Flows, Flow{From: i, To: i + 1, Value: 1})
	}
	if _, err := chain.Draw(t.Context()); err == nil {
		t.Error("nine layers fit into a picture")
	}
}
