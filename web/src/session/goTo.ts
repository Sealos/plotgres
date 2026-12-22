/** Leaves Plotgres. A module of its own, because tests cannot replace window.location. */
export function goTo(url: string) {
  window.location.assign(url);
}
