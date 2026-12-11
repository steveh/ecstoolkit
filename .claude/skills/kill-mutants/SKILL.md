---
name: kill-mutants
description: One iteration of growing test coverage with gremlins mutation testing. Picks the function with the most surviving or uncovered mutants, writes tests until gremlins kills them, and commits. Run repeatedly with `/loop /kill-mutants`. Use when asked to "kill mutants" or to improve test coverage with gremlins.
---

# Kill mutants

Each iteration adds tests for one function. Gremlins proves each test works: it changes the code (a mutant), and the test must fail. A killed mutant is the evidence that a test is not tautological.

Work on the `test/mutation-coverage` branch. Do not push. Run `go` commands with the sandbox disabled.

ecstoolkit is a library imported by the lilregie CLI. Never change an exported identifier, signature or interface; report the change instead.

## Steps

1. If the current branch is not `test/mutation-coverage`, stop and ask.
2. Count the unpushed commits with `git rev-list --count @{upstream}..HEAD`. If the branch has no upstream, use `origin/main..HEAD`.
3. If there are 10 or more unpushed commits, end the loop and list the commits for review.
4. Run `go tool gremlins unleash -s -o <scratchpad>/gremlins.json ./...`.
5. Rank the functions:

   ```sh
   jq -r '[.files[].mutations[] | select(.status=="LIVED" or .status=="NOT COVERED") | {fn: (.id | split(":")[0:2] | join(":")), s: .status}] | group_by(.fn) | map({fn: .[0].fn, lived: (map(select(.s=="LIVED")) | length), uncovered: (map(select(.s=="NOT COVERED")) | length)}) | sort_by(-.lived, -.uncovered) | .[:15][] | "\(.lived)\t\(.uncovered)\t\(.fn)"' <scratchpad>/gremlins.json
   ```

6. If the list is empty, end the loop and report that no targets remain.
7. Take the first function in the list. Read the function, its callers and the tests in its package.
8. Decide which case applies, and do the work for that case. Prefer a refactor that makes logic testable over a `//nomutant` directive.
   - The function has logic that a test can reach now: write tests.
   - The function mixes logic with AWS calls or websocket and data channel I/O: refactor so a test can reach the logic, then write tests. Extract the branches, loops and formatting into unexported pure functions, or make an unexported function take an interface instead of an AWS client or connection. The refactor does not change behaviour or any exported API. Once only the wiring is left, add `//nomutant:all <reason>` above it, naming the functions that now hold the logic.
   - The refactor would change an exported API or span several packages: add `//nomutant:all refactor needed: <what>` on its own line above the function, and report it.
   - The function is only one AWS call, websocket I/O or error wrapping, with nothing to extract: add `//nomutant:all <reason>` on its own line above the function.
   - A LIVED mutant is equivalent, so no test can tell it apart from the original: add `//nomutant:<type> <reason>` at the end of that line. Use the type name in kebab case, for example `conditionals-boundary`.
9. Write tests following the "Testing" section of `README.md`.
10. Run `go tool gremlins unleash -S lc ./<package dir>`.
11. If a mutant in the function still shows LIVED or NOT COVERED, add a test case for it, or apply a `//nomutant` directive from step 8. Then do step 10 again.
12. Run `mise run check`. Fix every failure.
13. Commit only after `mise run check` exits 0. Run the check and the commit as separate Bash calls: a hook rejects a `git commit` chained after other commands. Commit the refactor and the tests in separate commits, with short imperative messages, for example `Test NextSleepTime with a zero ratio`.
14. Report the function, the mutants killed, each `//nomutant` directive with its reason, and the module totals (`mutants_killed`, `mutants_not_covered`) before and after.

## Rules

- Change one function per iteration.
- Do not weaken or delete an existing test.
- Do not add a `//nomutant` directive to avoid writing a test that is possible, or to avoid a refactor that step 8 allows.
- gosec flags httptest handlers that redirect using `r.Host` (G710). A `//nolint:gosec` with a reason is fine in tests.
