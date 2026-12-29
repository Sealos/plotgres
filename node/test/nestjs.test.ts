import { check } from "./check.ts";

const cwd = `${import.meta.dirname}/large/nestjs`;
check({ name: "NestJS", command: ["dist/main.js"], cwd });
check({ name: "NestJS with forRootAsync", command: ["dist/main.js"], cwd, environment: { ASYNC: "true" } });
