package store

// Array is an expression for an array in a parameter, such as $1, whose elements have the given type. It belongs into
// statements that run for each card, because PostgreSQL then plans them once for a connection, and not each time.
//
// PostgreSQL keeps a plan for all values only if it looks hardly worse than those for the values that came. For the
// first it takes an array to have 10 elements, and for the others it counts them. Nearly every array here has one, so in
// longer statements the kept plan loses each time, and planning takes many times as long as the statement itself. A
// subquery hides the length from both. TestCardIsPlannedOnce finds a statement that needs this.
func Array(parameter, elements string) string {
	return "(SELECT " + parameter + "::" + elements + "[])::" + elements + "[]"
}
