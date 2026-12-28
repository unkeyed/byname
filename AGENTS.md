# Working on Byname

Read CONTRIBUTING.md for setup and house rules. Use the byname-checks skill in
[SKILL.md](.claude/skills/byname-checks/SKILL.md) to choose checks, especially
when running through Boat. Finish the web build before compiling Go in the
same checkout. Go embeds web/dist while the web build replaces its files.

In an isolated worktree, the guard rejects compound Git writes. Run the diff
and git add in two separate tool calls, even when asked to minimize calls.
Stage only the requested files. Before creating a PR through a workspace tool,
check git worktree list and ensure the head branch has its own checkout. If
missing, use the workspace's checkout flow without switching another task's branch.

Report checks run and gaps separately. If sign-in blocks a UI audit, continue
through the route table and page sources. Label visual and interaction checks
as unverified. Never weaken authentication to complete an audit.
