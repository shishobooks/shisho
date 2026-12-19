import { execFileSync } from "node:child_process";
import { availableParallelism } from "node:os";

import { afterEach, expect, it, vi } from "vitest";

// Have mise render the command with its real environment and templates,
// but echo it instead of building the app or starting the full test suite.
function task(name: string, hosted = false) {
  return execFileSync(
    "mise",
    ["run", "--skip-deps", "--shell", "echo", "--quiet", name],
    {
      encoding: "utf8",
      env: { ...process.env, GITHUB_ACTIONS: hosted ? "true" : undefined },
    },
  );
}

it("limits only the local Xcode test build", () => {
  const local = task("ios:build");
  expect(local).toContain("-jobs 6");
  expect(task("ios:build", true)).toBe(local.replace("-jobs 6 ", ""));
  const manual = task("ios:run");
  expect(manual).not.toContain("-jobs");
  expect(manual).toContain("xcodebuild");
});

it.each(["test", "test:go", "test:race"])(
  "%s leaves Go coverage off",
  (name) => {
    expect(task(name)).not.toContain("-cover");
  },
);

vi.mock("node:os", () => ({ availableParallelism: vi.fn() }));

afterEach(() => {
  vi.unstubAllEnvs();
  vi.resetModules();
});

it.each([
  { hosted: false, cpus: 12, workers: 6 },
  { hosted: false, cpus: 7, workers: 6 },
  { hosted: false, cpus: 6, workers: undefined },
  { hosted: false, cpus: 4, workers: undefined },
  { hosted: true, cpus: 12, workers: undefined },
])(
  "Vitest defaults for $cpus CPUs with GitHub Actions $hosted",
  async ({ hosted, cpus, workers }) => {
    vi.mocked(availableParallelism).mockReturnValue(cpus);
    vi.stubEnv("GITHUB_ACTIONS", hosted ? "true" : undefined);
    vi.stubEnv("CI", hosted ? "true" : undefined);
    const { default: config } = await import("../vitest.config");
    expect(config.test?.maxWorkers).toBe(workers);
    expect(config.test?.coverage?.enabled).toBeFalsy();
  },
);
