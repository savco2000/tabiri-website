# Copilot Instructions

## Working Autonomously

- For clear, in-scope requests, proceed without asking permission for routine
	searches, edits, tests, and other reversible actions. Keep the work focused
	and report the outcome.
- Ask for clarification only when ambiguity could materially change the result,
	user changes make the task unsafe or impossible, or an action is destructive,
	externally consequential, or requires explicit approval.
- Follow the Commit Workflow below for commits. This autonomy guidance does not
	waive its commit-message approval or staged-change requirements.

## Development and Pull Requests

- The user may make changes while on `main`. When they ask to create a commit,
	follow the Commit Workflow to draft and get approval for the commit message
	first, then create and switch to a suitably named feature branch before
	committing. Do not ask the user to choose the branch name.
- Before creating or switching branches, inspect the worktree and branch state.
	Preserve all staged, unstaged, and untracked user changes; never discard,
	stash, or overwrite them. Creating a branch from the current `main` should
	retain its worktree changes. If Git cannot switch without risking changes,
	stop and explain the conflict instead of forcing the switch.
- Name branches with a concise, lowercase kebab-case description of the task.
	Check for a name collision first and choose a distinct name if needed. If the
	current branch already contains the task's work or an open PR, continue on
	that branch rather than creating another one.
- After the requested changes and relevant tests are complete, create a commit
	using the Commit Workflow below, push the feature branch, and open a PR
	targeting `main` when the user requests a PR. Do not merge unless explicitly
	asked.
- CI must pass before merging. Changes to `main` run the production deployment
	workflow; production deployment requires approval in the GitHub `production`
	environment. Never bypass that approval or deploy directly around the
	workflow.

## Commit Workflow

When the user asks to create a commit, follow these steps in order:

### 1. Draft the commit message

Use the template in `.gitmessage`. The rules are:

**Header** (max 50 characters)
```
<type>(<scope>): <subject>
```
- `type`: `feat` | `fix` | `docs` | `style` | `refactor` | `test` | `chore`
- `scope`: optional, specifies the area of the change (e.g. `deploy-vm`, `cloud-init`)
- `subject`: imperative present tense, no capital first letter, no trailing dot

**Body** (wrap at 72 characters)
- Explain *why* the change was made, not what
- Contrast with previous behaviour
- Imperative present tense

**Footer**
- Breaking changes: `BREAKING CHANGE: <description>`
- Closed issues: `Closes #<number>`

Present the drafted message to the user for review before doing anything else.

### 2. Wait for user approval

Do not stage files or run any git commands until the user explicitly approves the message. Approval phrases include (but are not limited to): "looks good", "ship it", "lgtm", "yes", "go ahead".

If the user requests changes to the message, revise and present again. Repeat until approved.

### 3. Prepare the feature branch

After the user approves the message, inspect `git status` and the relevant
diffs. If currently on `main`, create and switch to a task-named feature branch
without stashing or otherwise moving the worktree changes. Do not create a
branch if the current branch already carries this task. If the current `main`
has local commits or is behind/diverged from `origin/main`, preserve those
commits and explain the branch base before proceeding; never reset or rebase
without permission.

### 4. Commit staged changes

Once approved:
```bash
git commit -m "<header>" -m "<body>" -m "<footer>"
```
Omit `-m "<body>"` or `-m "<footer>"` if those sections are empty.

Commit only the changes the user has already staged. Do not stage additional
files unless the user explicitly asks you to do so.

### 5. Push to remote

```bash
branch="$(git branch --show-current)"
git push --set-upstream origin "$branch"
```

Push the current local branch to the remote branch with the same name. If the
remote branch does not exist, create it and configure the local branch to track
it. Never push to a different branch unless the user explicitly requests it.

Confirm to the user once the push succeeds.
