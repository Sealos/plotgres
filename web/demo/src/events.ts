/** What happened to the sample shop, this many days ago. The charts over time show it. */
export const events = [
  { daysAgo: 47, name: "New packaging", description: "Fewer broken teapots, we hope" },
  { daysAgo: 130, name: "Opened the phone app to everyone", description: "" },
];

/** The event as the API takes it. */
export const eventOf = ({ daysAgo, ...event }: (typeof events)[number]) => ({
  ...event,
  day: new Date(Date.now() - daysAgo * 86_400_000).toISOString().slice(0, 10),
});
