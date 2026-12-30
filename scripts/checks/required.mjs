// Says whether a pull request may be merged: every job has to succeed, except those that the plan left out. The job
// "Required" runs it, which is the only check that the rules of master ask for.
//
// NEEDS is what GitHub knows of all other jobs, and JOBS the names of those that had to run, by plan.mjs.
import { appendFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

/** The result of each job, and whether that is good. planned is null if there is no plan. */
export function judge(needs, planned) {
  return Object.entries(needs).map(([job, { result }]) => {
    const skipped = planned !== null && job !== "plan" && !planned.includes(job);
    return {
      job,
      result: skipped && result === "skipped" ? "not needed" : result,
      good: result === "success" || (skipped && result === "skipped"),
    };
  });
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const verdict = judge(JSON.parse(process.env.NEEDS), process.env.JOBS ? JSON.parse(process.env.JOBS) : null);
  const text = `| Job | Result |\n|---|---|\n${verdict.map(({ job, result, good }) => `| ${job} | ${good ? result : `**${result}**`} |`).join("\n")}\n`;
  console.log(text);
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, text);
  const bad = verdict.filter(({ good }) => !good);
  if (bad.length > 0 || verdict.length === 0) {
    console.log(`::error::${bad.map(({ job, result }) => `${job}: ${result}`).join(", ") || "There are no results."}`);
    process.exit(1);
  }
}
