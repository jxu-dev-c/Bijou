// Installs the skill beside this file for the agents on this computer, or
// for those the arguments name, and prints where. The skills package
// (github.com/vercel-labs/skills) knows the agents and their directories.
import { detectAgents, installSkills } from 'skills';

const cwd = import.meta.dirname; // empty of projects: only the computer's agents count
try {
  let agents = process.argv.slice(2);
  // installSkills by itself takes the agent it runs in alone, or every
  // agent it knows when it finds none.
  if (!agents.length) agents = (await detectAgents({ cwd })).agents.map((a) => a.id);
  const { installed, failed } = agents.length
    ? await installSkills('./bijou', { cwd, agents, scope: 'global', lockfile: false, telemetry: false })
    : { installed: [], failed: [] };
  console.log(JSON.stringify({
    installed: installed.map(({ agent, path }) => ({ agent, path })),
    failed: failed.map(({ agent, message }) => ({ agent, message })),
  }));
} catch (e) {
  console.error(e.message);
  process.exitCode = 1;
}
