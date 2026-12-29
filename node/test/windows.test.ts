import { check } from "./check.ts";

// Windows has no signal that a program could answer, so there the end comes at once.
check({ name: "Express on Windows", command: ["apps/express.js"], isNotClosed: true });
check({ name: "Hono on Windows", command: ["apps/hono.js"], isNotClosed: true });
