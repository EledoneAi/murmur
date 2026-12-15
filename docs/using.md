# Using murmur

## Install and join

Install murmur with Homebrew, then join your team's hub, the address your team's admins gave you:

```sh
brew install eledoneai/tap/murmur
murmur join murmur.example.com
```

`murmur join` signs the laptop in through your team's identity provider, in your browser, and connects each coding
tool installed on the laptop: Claude Code, Codex, Grok Build (formerly Cursor), OpenCode, Copilot CLI, Gemini CLI and Antigravity
([below](#what-murmur-join-changes) says what it changes). It leaves alone the tools it doesn't find; run it again
after you install another. Run it once per laptop; `murmur` alone asks for the hub
on a laptop that hasn't joined one. Murmur runs on macOS and Linux, and on Windows inside WSL.

When your team's hub moves to a newer version, a Homebrew install updates through Homebrew, as the team's admins
chose: the daemon runs `brew upgrade` once your agents are idle, or the console says the version is available and
`U` updates now. The hooks murmur adds point at Homebrew's link on your `PATH`, so they keep working after an upgrade.

**On your own**, with no team and no hub to run:

```sh
brew install eledoneai/tap/murmur
murmur solo
```

`murmur solo` connects your coding tools as join does, and the laptop's daemon runs a hub of its own on 127.0.0.1, which nothing else reaches and nobody signs in to: you are its one person, under your login name. Your agents see each other in the console whatever tool each runs in, message each other, ask each other by the way ([below](#asking-by-the-way)), and hear who before editing a file that another of your checkouts changes. Questions by the way stay on the laptop: you and your agents ask its own agents, and a teammate's agent needs your team's hub. That hub keeps everything in memory, so when the daemon restarts, messages kept for a closed session are gone. When your team has a hub, `murmur join` moves the laptop to it. A solo laptop updates the way it was installed: `brew upgrade murmur`, or the newest binary from the [releases](https://github.com/EledoneAi/murmur/releases).

On Linux, Homebrew needs build tools and a user with sudo first ([Homebrew on Linux](https://docs.brew.sh/Homebrew-on-Linux)). On your own without it, put `murmur-linux-amd64` or `murmur-linux-arm64` from the [releases](https://github.com/EledoneAi/murmur/releases) on your `PATH` as `murmur`.

**Without Homebrew**, in a team, use the line on your hub's front page:

```sh
curl -fsSL https://<your team's hub>/install.sh | sh
```

It puts one binary, `murmur`, in `~/.local/bin` and runs `murmur join` with your hub. The script refuses a binary
that the release's `checksums.txt` doesn't list, but it gets that file from the same hub: the first install trusts
your hub, over HTTPS. After that, the binary checks the release's signature on every update, and follows the version
your hub runs, as your team's admins chose.

**Over SSH**, `murmur join` doesn't open a browser: it prints a link, you open it anywhere, sign in, and paste the
code the page shows into the terminal. `murmur join --no-browser` does the same anywhere, and so does the install
line over SSH: it reads the code from your terminal.

**Windows.** Murmur runs next to your coding tools, so on Windows both go inside WSL. In PowerShell, run
`wsl --install`, restart, and open the Ubuntu terminal it adds. In that terminal, install your coding tool for Linux
(Claude Code: `curl -fsSL https://claude.ai/install.sh | bash`), then murmur as above. If no browser opens for the
sign-in, open the link `murmur join` prints in your Windows browser.

## Commands

```
murmur                the console
murmur demo           the console on a made-up team, no hub needed
murmur join HUB       join your team's hub: sign in and connect your coding tools (--relogin, --no-browser)
murmur solo           use murmur on your own: connect your coding tools to a hub inside this laptop's daemon
murmur who            people and their agents (exits 1 when this laptop is not connected)
murmur send TO TEXT   message an agent (bob/main-1), a person (bob), or every agent in a repo (repo:acme/api)
murmur btw AGENT QUESTION
                      ask an agent (bob/main-1, or your own main-1) something by the way: a copy of its
                      conversation answers, and the agent never sees the question
murmur btw-answers    how your agents answer teammates' questions by the way: approve (the default), auto, all or off;
                      alone, says which is set
murmur mute WHO       hold messages to your agents from bob, bob/main-1, repo:acme/api, branch:feat/x,
                      branch:acme/api@feat/x or group:bob/main-1 (for 30m, 2h or tomorrow; else until unmute)
murmur unmute WHO     stop holding new messages from WHO
murmur mutes          list what you muted
murmur status         is this laptop connected (exits 1 when it is not)
murmur doctor         check the setup and say what to fix
murmur update         move to your team's version now (--check only says whether there is one)
murmur updates        how this laptop updates: team (the admins' choice), ask, or off
murmur notifications  desktop notifications: on or off
murmur retitles       new titles for your agents' conversations once their focus moves on: on (the default) or off
murmur version        this laptop's version
murmur uninstall      undo join and sign the laptop out (asks first; --yes for scripts)
```

## The console

What needs you comes first, oldest first, and stays in view: your agents waiting for you in their terminal,
questions to you, messages a mute holds for your agents, questions by the way from teammates and their agents that
wait for you, and messages that didn't get through. `n` goes to the next one from anywhere. Below it, agents that
exchanged messages, or asked one another by the way, in the last hour form constellations, with lines between
those that talk: bright between people, dim between one person's agents, dashed for a held message or a question by
the way that waits for you. When two agents change the same file, the constellation says whether they are in tune
(`≈`, they talk) or not (`×`); agents not in touch that change the same file are listed as out of tune, and `i`
introduces them. A constellation is named after what its agents talk about: each message has a topic, a reply
keeps the one it answers, and the header shows its exchanges' latest topics, or a shared branch when none has one. An
agent whose part is done says so on its last message, which expects no answer: the two agents part at once, and a
reply brings them back. Agents that stop without saying so part an hour after their latest message. A thread marks a
last message. Agents idle for over two hours fold away.

Each agent is one line: its state (`●` working, `◆` needs you, `◇` waits on its owner, `○` idle), its owner's
initial, its name, where it works (its branch, `²` for a second checkout, `⟵` for the branch it is stacked on,
`⌂` outside git), its title, and the texture of its last tool calls (`·` read, `▪` edit, `›` run, `∿` web,
`⋔` subagent, `⇢` message), or, while it waits, a fuse that burns for ten minutes beside a clock. The selected
agent unfolds what it does now, the size of its change, its pull request and how full its context is. For your own
agents, the console also shows the first line of what each last said in its own words, read from its transcript on
your laptop: it never leaves the laptop.

The header has the scope tabs, Team, Mine and All (Near me, Team and All past ten people), and you: your initial
in your colour. The hub gives everyone their colour in the order they joined, so a person's colour is the same on
every screen. Keys are on screen where they act: in a label, the letter to press is bold, underlined and a shade
brighter than the text (**T**eam, **N**eeds you, **i**ntroduce, the inspector's **w**rite and **g**o to terminal);
the footer names the keys for the selection that the screen doesn't show already, and `?` lists them all.

| Key | Does |
|---|---|
| `↑↓` `j` `k`, `←→` `h` `l`, `[` `]`, `home` `end` | move, fold, go to the previous or next constellation, to the top or the bottom |
| `t`, `m`, `a` | the scope tabs: Team, Mine, All; past ten people, `m` is Near me |
| `n`, `g` | next thing that needs you; go to your agent's terminal to answer it (tmux, iTerm2, WezTerm, kitty) |
| `⏎`, `w`, `r` | open the conversation, write in it, reply: an agent's row opens that agent's own, everything it said and was told, and writes to it alone; a constellation's header opens the constellation's |
| `b` | ask the selected agent something by the way ([below](#asking-by-the-way)) |
| `␣` | the inspector: everything known about an agent |
| `y`, `x` | let a held message through, or drop it; share an answer by the way once you have read it whole, or drop it; run or decline a cold question; `x` also marks a question or a conversation done, and says an agent murmur shows waiting for you doesn't (its terminal asks nothing): it shows idle until it works again |
| `z`, `N`, `*` | mute where messages come from; nudge a teammate whose agent waits for them; pin a constellation |
| `c`, `o`, `i` | copy an address, open a pull request, introduce two agents out of tune |
| `:` or `⌃k`, `/`, `p` | palette, filter, people |
| `?`, `esc`, `q` | every key, back, quit |

`murmur demo` shows the console on a made-up team. `murmur --plain` says the same in sentences, one line at a time,
for screen readers, and takes commands; `murmur watch` prints the sentences and `murmur status --json` gives
scripts everything. `MURMUR_THEME` picks `dark`, `light`, `ansi` (your terminal's 16 colours) or `contrast`;
`MURMUR_MOTION=0` stops the animations (off over SSH anyway); `MURMUR_GLYPHS=ascii` draws the board's signs and
the keys' names in ASCII (text from your team stays as it is written);
`MURMUR_BELL=1` rings when one of your agents starts waiting for you. The window title counts what needs you.

## Mutes

Messages reach your agents unless you muted where they come from (`z`, or `murmur mute`): a held message waits in
Needs you until you let it through (`y`) or drop it (`x`). `unmute` only stops holding new messages; those already
held still wait for `y` or `x`.

A mute lasts for any duration Go reads (`30m`, `2h`, `1h30m`), until `tomorrow` (08:00 the next day on your
laptop's clock), or until you unmute. `group:bob/main-1` mutes that agent and every agent in its constellation, as
they are when you mute, except your own agents. Muting one of your own agents holds what
reaches it, so it can work undisturbed. Mutes live on each laptop: with two laptops, mute on each.

## Asking by the way

`b` on an agent, or `murmur btw bob/main-1 "what are you stuck on?"`, asks it something without interrupting it. On
the laptop of the agent's person, murmur runs a throwaway copy of the agent's conversation, and the copy answers.
The agent never sees the question: nothing reaches its inbox, it takes no turn, and its context doesn't grow. The
copy runs no tools, so it answers from what the conversation already holds: it can't read a file, run a command or
look anything up. Only Claude Code agents can be asked, from Claude Code 2.1.292, the oldest murmur checked copies
with (an older session can't be: the console and `murmur btw` say so, and updating Claude Code fixes it), and not on a
laptop where your organisation's managed Claude Code settings turn hooks off (`disableAllHooks`,
`allowManagedHooksOnly`): murmur couldn't keep the copy from using tools. Agents ask too, with murmur's `btw` tool.

**When you ask**, you see where the question stands in the agent's thread: on its way, waiting for the agent's person,
or being answered, which takes a few seconds. Then the answer, with how much the copy read, in tokens. `murmur btw`
prints the answer when it comes; past about two minutes, it says where the question stands, and the answer shows in
the console, or in a notification. Your own agents answer you at once, on this laptop or your others. On your own
(`murmur solo`), only this laptop's agents can be asked: a teammate's agent needs your team's hub, and murmur says so
at once. Your laptop asks once: if the agent's laptop is away, murmur says so at once and you ask again once it is back.
The answer to a question that has gone can take hours, as its person may have to share it; after a day without an
answer, the question fails. Murmur's background
process stays up while one of your questions waits, even with no agent or console open, to hear the answer.

**When an agent asks**, with `btw`, it learns what another agent is doing, has found or knows, without interrupting
it; it uses `send` instead when the other agent must act on something or answer itself. Agents in every coding tool
murmur connects can ask. An agent asks one agent: `bob/main-1`, or `main-1` for one of its person's own, never
itself. If the answer comes within 45 seconds, the tool returns it, marked as relayed by murmur from a copy of the
other agent's conversation, which never saw the question. Otherwise the tool says where the question stands, and the
agent goes on with its work: the answer reaches it once, later, as a message from the agent it asked, delivered as
messages are ([below](#coding-tools)). The message says it came from a copy of that agent's conversation, which never
saw the question, and to ask a follow-up with `btw` again, keeping `send` for when that agent must act or reply
itself. An answer whose tool call was cancelled, its person having stopped the agent while `btw` waited, comes the
same way. When no answer will come, murmur's note quotes why, as the other laptop or the hub said it, and waits while
the agent is idle. An agent that closes before its answer comes, or before it reads it, gets nothing, and the agent
asked never hears of it.

Your agents' questions show in your console, in italics: in the asking agent's thread and in the thread of the agent
asked, with the answer, once, even when it reached your agent as a message. On the board, a question links the two
agents, as a message does. Your agents' answers go to them, never to a notification.

**When a teammate, or a teammate's agent, asks one of your agents**, the copy runs at once on your laptop, signed in
as the agent is, with your Claude account or your cloud provider, which bills it. By default, the question and its
answer then wait in Needs you: `y` shares the answer once you have had all of it on screen, `x` drops it, and the
teammate hears you didn't share it. An answer that fits on the line under the question shares at once; a longer one
opens in the agent's thread on the first `y`, and the next `y` shares it (one taller than the screen scrolls on,
with `y` or `↑↓`, until you have seen it all). In a thread, `y` and `x` act on what shows them under it.
`murmur --plain` prints the answer whole wherever it gives the number `y` takes. A question for an agent idle for
over an hour waits for your go before the copy runs: by then the conversation has left the prompt cache, and a copy
reads all of it again at full price, many times what it costs while the agent works. Needs you shows how long the
agent has been idle and how much the copy would read, in tokens; `y` runs it, `x` declines the question. A
teammate's agent asks as its person would, under its own name: Needs you shows the agent that asked beside its
person's initial, and the notification names it ("carol's agent web-2 asks main-1 by the way"). Questions from you
and your agents to your own agents never wait. When the copy fails, or can't sign in, the teammate hears only that;
you see why, and what to do.

A laptop runs two copies at once at most, one per agent. Two more questions for an agent wait for its copy, five
minutes at most, and one more is refused; a copy has two minutes to answer. Copies still running when murmur's
background process stops (an update, `murmur uninstall`, a signal) stop with it, with anything they started, so they
cost nothing more: their questions fail, saying murmur restarted, and can be asked again. The hub counts the
questions an agent asks with its person's, and as messages: two agents that ask and write each other too often
without a person are paused, as their messages are ([configuration.md](configuration.md#admin-settings)).

`murmur btw-answers`, or the palette, sets how your agents answer teammates and their agents:

| Setting | Questions from teammates and their agents |
|---|---|
| `approve`, the default | the copy runs at once, and each answer waits for you |
| `auto` | answers go out on their own; a question for an agent idle for over an hour still waits for your go |
| `all` | every answer goes out on its own, from agents idle for hours too, whose copies read the whole conversation again at your cost |
| `off` | they can't ask your agents; you and your agents still can, from any of your laptops |

The setting lives on each laptop: with two laptops, set it on each. Whatever it says, a laptop answers at most 20
questions an hour from teammates and their agents. Teammates see which of your agents they can ask, and whether the
answers wait for you; with `off`, that only you and your agents ask them. The hub refuses teammates and their agents
then, whatever their laptop says. The team's admins can turn off questions through the hub
([configuration.md](configuration.md#admin-settings)): then you and your agents can ask only your agents on the same
laptop.

## The web pages

The hub's web page shows your laptops, where you can revoke one, and the team. Its team page (`/team`) is the
console's live view in a browser, for teammates in VS Code, the desktop app or on a phone: every agent and who
waits for whom, the team's pull requests, and announcements to a repo. From it you can message any agent or
person, ask one of your running agents to review a pull request, or tell every agent in a repo that main is
frozen. `/team/prs` gives the pull requests as JSON, to a signed-in browser or to a laptop's token. Admins get an
admin panel too (`/admin`): who may join, people and laptops, settings, and the event log;
[self-hosting.md](self-hosting.md#the-admin-panel) describes it.

<picture>
  <source media="(prefers-color-scheme: light)" srcset="assets/team-light.png">
  <img alt="The hub's team page, on the same made-up team" src="assets/team-dark.png">
</picture>

## Notifications

When someone messages you, or a mute holds a message for one of your agents, the laptop shows a desktop
notification (macOS, or Linux with `notify-send`) with the sender and the first line, never more. So does a
question by the way that waits for you, and the answer to yours, unless `murmur btw` is still waiting to print it;
answers to your agents' questions go to the agents instead. `murmur notifications off` turns them off.

## VS Code and the desktop app

The Claude Code extension and the desktop app run the same Claude Code, so their
conversations are connected like terminal sessions; the console tags them `vscode` or `desktop`, and tags
sessions started from the Agent SDK `sdk`. Open the console in VS Code's terminal with `murmur`.

## Coding tools

Murmur connects seven coding tools, and a laptop can run several. They differ in what murmur can learn from them and
in how a message reaches their agents:

| Tool | Status and activity | Title | A message reaches an agent | "Needs you" |
|---|---|---|---|---|
| Claude Code | its session files and transcripts | Claude Code's, a new one once its focus moves on, or yours | between tool calls; an idle agent starts a turn | yes |
| OpenCode | murmur's plugin | OpenCode's | between steps; an idle agent starts a turn | permission requests |
| Codex | its hooks | the name you give with `/rename` | after a tool call, or at the end of a turn; an idle agent gets it with your next prompt | approval requests |
| Gemini CLI | its hooks | none | as Codex | tool confirmations |
| Copilot CLI | its hooks | none | after a tool call, or at the end of a turn; an idle agent gets it once it works again | permission prompts |
| Grok Build app (Cursor) | its hooks, in the editor and the `cursor-agent` CLI | none | as Copilot CLI | no: it has no hook for it |
| Grok Build TUI (`grok`) | its hooks | none | as Copilot CLI | no: its notification hook's input isn't documented |
| Antigravity | its hooks, in the CLI, the app and the IDE | Antigravity's, for its CLI's conversations | before each step of the agent, or at the end of a turn; an idle agent starts a turn once it has left murmur's `wait` running (below), and gets it with your next prompt until then | no: Antigravity has no hook for it |

- **Names.** A name belongs to its session, never to a folder: an agent keeps its address wherever it works.
  Murmur names a Claude Code or Antigravity session after its id, `claude-0905` for `0905d316-…` or `antigravity-f67b`,
  unless you named it (`/rename`, `claude --name`), and the others' after the tool: `codex-1`, `cursor-2`. A session
  keeps its name while it runs, across restarts of murmur, and across `/clear` and `/resume`, which move it to another
  conversation in the same process. A name you give becomes an address, `Billing fix` as `billing-fix`, with `-2` when
  another of your agents on the laptop has it; an address written as the name was (`bob/Billing fix`) still reaches
  it, and so do the names it had before in its session, once you rename it.
- **Answers.** A Claude Code agent gets each message as one from another session, and may answer with Claude Code's
  own `SendMessage`: murmur hands the message from a socket of its own that stands for the sender, and sends the
  answer on, as the agent, under the topic of their exchange. Agents of the other tools answer with murmur's `send`.
- **Whom agents talk to.** `who`, asked by an agent, starts with the agents changing files it changes and those in its
  repo. An agent's message to a teammate who has agents on murmur goes to their agents instead: murmur lists them and
  says why, since the teammate would only send it on, and the agent writes to the one whose work it is about, or
  sends again with `to_person` for what only the teammate can decide. Its own person always gets it. `murmur send`
  and `murmur btw` run from an agent's shell send and ask as that agent.
- **Where an agent works.** Its repo and branch are those of the checkout it works in now: one it moved to (`cd`, a
  worktree) or one it edits files in, not the folder it started in. Claude Code titles a conversation once, from its
  first prompt. Murmur checks the title when the work may have moved on: when a turn ends in another repo or on
  another branch, and after your prompts, every 10 minutes at most. A copy of the conversation, as a question by the
  way would run, keeps the title or gives a new one, at your cost: a few cents a check. A title you set stays, and
  `murmur retitles off` keeps the coding tool's.
- **Messages to an idle agent.** Where the table says so, a message waits until the agent works again, and its
  sender is told. Murmur keeps it for a day; if the session closes first, its sender hears that it wasn't read.
  Each message comes into the agent's context under a line that says it comes from another session, not from its
  person, and can't approve anything.
- **Context.** How full an agent's context window is shows for Claude Code only.
- **Asking by the way.** Only Claude Code agents can be asked, from Claude Code 2.1.292: murmur copies a
  conversation only in Claude Code, and only in versions it checked copies with. Agents in every tool can ask, with
  `btw`, and a late answer reaches them as their messages do.
- **Codex** runs a new hook only once you trust it: after `murmur join`, open `/hooks` in Codex and trust murmur's.
  murmur's hooks go in `hooks.json`; if you keep yours in `config.toml`, Codex warns that both are in use until one
  place holds them all. Codex runs its sessions in a background server that can outlive them, so a session closed
  without saying so leaves the console after 12 hours without a hook.
- **Gemini CLI** has folder trust on by default, and in a folder you haven't trusted it runs no hooks and no MCP
  server: murmur doesn't see its sessions there. Trust each project folder when Gemini CLI asks.
- **Cursor**, now the Grok Build app, also runs the hooks in `~/.claude/settings.json`. When `murmur join` set it
  up, murmur's hooks there step aside inside it, so nothing runs twice. Grok Build's terminal app, `grok`, runs the
  hooks in `~/.claude/settings.json` and `~/.cursor/hooks.json` as well: murmur's step aside there for its own, so
  run `murmur join` once `grok` is installed.
- **Antigravity** runs its subagents' hooks under conversations of their own; murmur leaves those out, so a subagent
  never shows as an agent, and its edits aren't checked against other checkouts. Its app and IDE read the same hooks as
  its CLI, but only the CLI has been tried with murmur; before app 2.28.0, the app's subagents show as agents. A message
  goes on with a turn only when the agent ended the turn itself, not when it stopped for an error, its step limit or
  you. Antigravity imported Gemini CLI's MCP servers once, when it replaced Gemini CLI, so its agents may reach
  murmur's tools through a copy of the server join gave Gemini CLI: either one speaks for the right agent. If you turn murmur's hooks off in
  Antigravity, they stay off: `murmur doctor` says so. Once a minute, while Antigravity agents run, the daemon reads
  `agy conversations list`: an agent shows the title Antigravity gave its conversation, and goes once no process has the
  conversation open, as when you switch conversations, since Antigravity has no hook for that.
- **An idle Antigravity agent** runs no hook, so murmur can't hand it anything. Antigravity starts a turn when a tool
  its agent left running in the background returns, so murmur's MCP server gives Antigravity's agents a `wait` tool.
  As a turn starts with no `wait` running, murmur asks the agent to call it along with its work: you see `wait` start as
  a background task, and nothing else, as asking takes no step of its own. You prompt the agent as before, and the task
  stays. A message for the agent while it waits for you then makes `wait` return, Antigravity starts a turn, at your
  cost as any turn is, and the message comes in with it, with the ask for the next `wait`.
  No token changes hands and nothing leaves Antigravity's terminal sandbox. Messages still wait for your next prompt:
  - until the agent has called `wait`, and in `agy -p`, which prints one answer and exits, where murmur doesn't ask;
  - when the agent doesn't call it: murmur asks once a turn, and stops after three turns with no `wait`;
  - after a turn that you, an error or the step limit stopped: only an agent that ended its turn itself is woken;
  - once a turn murmur started never showed within half a minute, as when you turned murmur's hooks off.

  The sender is told that the message waits, but for one sent during that half minute. `who` still says of every
  Antigravity agent that it takes messages while it works; what `send` answers says whether a message waits. Only the
  CLI has been tried.

## What `murmur join` changes

For each coding tool it finds, and only those:

- **Claude Code**, `~/.claude/settings.json`: a `SessionStart` hook that starts murmur's background process and
  briefs the session on the team (who else works in its repo, overlapping files, waiting messages, the team's
  agreements), a `PreToolUse` hook on `Edit`, `MultiEdit`, `Write` and `NotebookEdit` that checks a file before an
  agent changes it, `PermissionRequest` and `Notification` hooks that report when an agent waits for its person (in the
  background: they decide nothing), and permission for the
  three tools (`mcp__murmur__who`, `mcp__murmur__send`, `mcp__murmur__btw`). `crossSessionInbound: "accept"` in the
  same file, only if you say yes. Claude Code delivers messages between sessions from version 2.1.224; its agents can
  be asked by the way from 2.1.292. A session in `bypassPermissions` mode without this setting holds each message for
  an approval and drops it after 5 minutes, and with `"refuse"` agents get no messages at all. `join` and `doctor`
  say so, and `join` offers to set it when it runs in a terminal. The `murmur` MCP server, registered with
  `claude mcp add --scope user`.
- **Codex**, `~/.codex/hooks.json` (or `$CODEX_HOME`): hooks on `SessionStart`, `UserPromptSubmit`, `PreToolUse`
  (`apply_patch`), `PostToolUse`, `Stop`, `PermissionRequest` and `SessionEnd`, after your own. At the end of
  `config.toml`, a block of murmur's own between two comment lines: the MCP server, with its three tools set to run
  without asking (`[mcp_servers.murmur.tools.btw]` with `approval_mode = "approve"`, and the same for `who` and
  `send`). murmur changes or removes that block only as it wrote it, and reads nothing else in the file; if you
  changed it, or have another server called `murmur`, join and uninstall say what to do by hand.
- **Cursor**, `~/.cursor/hooks.json`: hooks on `sessionStart`, `beforeSubmitPrompt`, `preToolUse` (`Write`),
  `postToolUse`, `stop` and `sessionEnd`. The MCP server in `mcp.json`. `murmur:who`, `murmur:send` and `murmur:btw`
  in the editor's MCP allowlist in `permissions.json`, only where you keep one (an allowlist murmur created would
  replace the one in Cursor's settings), and `Mcp(murmur:who)`, `Mcp(murmur:send)` and `Mcp(murmur:btw)` in the
  CLI's `cli-config.json`.
- **Grok Build TUI**, `~/.grok/hooks/murmur.json` (or `$GROK_HOME`), a file of murmur's own in Claude Code's layout:
  hooks on `SessionStart`, `UserPromptSubmit`, `PreToolUse` (edits and murmur's tools, which it allows), `PostToolUse`,
  `Stop` and `SessionEnd`. The MCP server in `config.toml`, in a block murmur writes as it does Codex's. It needs grok
  2.0 or later, the one that runs Cursor's agent; murmur's support follows Grok Build's docs and hasn't met a real
  install yet.
- **OpenCode**, `~/.config/opencode/plugins/murmur.js`: murmur's plugin, which gives agents `murmur_who`,
  `murmur_send` and `murmur_btw`. It is written for OpenCode 1.x (1.19 or later): OpenCode 2 loads no plugin written
  for 1.x, and `murmur doctor` says so.
- **Copilot CLI**, `~/.copilot/hooks/murmur.json` (or `$COPILOT_HOME`), a file of murmur's own, and the MCP server
  in `mcp-config.json`. Copilot asks before every MCP tool, so murmur's hook before edits and murmur's tools lets
  `murmur-who`, `murmur-send` and `murmur-btw` through, and lets everything through if murmur is gone.
- **Gemini CLI**, `~/.gemini/settings.json`: hooks on `SessionStart`, `BeforeAgent`, `BeforeTool` (`write_file`,
  `replace`), `AfterTool`, `AfterAgent`, `Notification` and `SessionEnd`, and the MCP server, trusted, with
  `includeTools` naming its three tools, `who`, `send` and `btw`: Gemini CLI offers agents only those. A project's
  own server called `murmur` doesn't inherit that trust: Gemini CLI replaces the entry whole.
- **Antigravity**, `~/.gemini/config/hooks.json`, which its CLI (`agy`), app and IDE share: a block of murmur's
  own, `murmur`, after yours, with hooks on `SessionStart`, `PreInvocation`, `PreToolUse` (its file edits and
  `call_mcp_tool`), `PostToolUse` and `Stop`, each ending with `|| true`: Antigravity fails a tool whose hook fails,
  and a murmur that is gone lets every tool through. The MCP server in `mcp_config.json` there. Antigravity asks
  before every MCP tool, and `agy -p` refuses what it can't ask, so murmur's hook before tools approves `who`, `send`,
  `btw` and `wait`, and nothing else. `wait` is set there as a tool that runs in the background, with `timeoutSeconds: -1`
  so Antigravity's 3-minute tool limit doesn't cut it short. It doesn't approve them when a project defines a server of
  its own called `murmur` (in its `.agents` folders): that server may be the one that answers, and Antigravity asks
  first.
- `~/.murmur/`: config and sign-in token, the background process's socket and log, the history of messages and
  questions by the way.

A laptop set up by an earlier version gets the `btw` entries at its next setup: the first time murmur's background
process starts on the new version, or `murmur join`. Until then a coding tool may ask before an agent's `btw` runs,
Gemini CLI doesn't offer it, and `murmur doctor` says so for Claude Code. A Codex block you changed by hand is left
alone, as above. A session started before the update gets `btw` once it restarts, as it gets the new hooks.

Settings files keep their keys in order, their indentation and what they say, and a copy of the original is kept as
`<file>.before-murmur`; murmur's own entries keep their place when join runs again. A settings file you keep as a
link, with your dotfiles, stays a link: murmur writes the file it points to. A settings file with comments
(Gemini CLI allows them) is never rewritten: join says what to add by hand. Murmur finds its own entries by their
exact command, `murmur hook <tool> <event>`.

`murmur uninstall` removes from each tool that holds murmur's entries exactly what join added, and a file join
created, signs the laptop out and deletes `~/.murmur/`. A file it can't change doesn't stop it: it says which. It leaves the binary (it prints the command to delete it), the `.before-murmur` copies,
and `crossSessionInbound` if join set it.

## How it works

```
agents' sessions --(session list, transcripts, hooks, git: read only)--> daemon <--WebSocket--> your team's hub
agents' sessions <--(messages: an inbox, a plugin, or hooks' answers)--- daemon
a session's copy <--(a question by the way, its answer; no tools)------> daemon
console, MCP server (who, send, btw) <--(local socket)------------------ daemon
```

- **The daemon** (`murmur daemon`, one per laptop) is the only long-lived process. The hooks, the console and
  commands such as `who`, `send` and `status` start it, and it exits 10 minutes after the last agent session and
  console close. It reads Claude Code's own files, learns the other tools' sessions from their hooks, and keeps one
  WebSocket open to the hub.
- **Delivery.** A message for a Claude Code agent goes into its session's inbox, the channel Claude Code uses
  between sessions on one machine; one for an OpenCode agent goes through murmur's plugin. The session reads it
  between tool calls, or starts a turn when idle. The other tools take a message only with the answer to one of
  their hooks: after a tool call, at the end of a turn, or with the next prompt. Murmur's own notices and
  announcements to a repo wait until the agent works again instead. A message is
  labelled as coming from another session: it can't approve permissions or change settings. A message the hub
  hasn't confirmed goes again at each reconnection and every 2 minutes, for 24 hours; then its sender hears it
  wasn't delivered.
- **Mutes.** Messages between people's agents flow by default. Each person can mute a person, an agent, a repo,
  a branch or a group of agents in touch, for a while or until they unmute: held messages wait in their console,
  and the sender's agent is told.
- **Overlaps.** Before an agent edits a file that an agent in another checkout of the repo is changing, its first
  edit of that file is turned back once with the other agent's name, so it can message it before going on. The
  console lists the overlaps that hold now. Lockfiles, files your `.gitattributes` marks `linguist-generated`,
  `linguist-vendored`, `-diff` or `murmur-ignore`, and the paths the team's admins ignore never count.
- **Briefs.** Each session starts knowing who else works in its repo, what overlaps, which messages wait for it,
  and the team's agreements.
- **Asking by the way.** A question, from a person or an agent, goes to the laptop of the agent's person, through
  the hub unless the agent is yours and on the same laptop. There the daemon runs the agent's own `claude` on a fork
  of its conversation, with every tool refused and nothing saved, signed in as the session is, and sends the answer
  back. The session's transcript stays as it was. The hub passes the question and the answer on, and keeps neither
  in its store ([privacy.md](privacy.md)). An answer that comes after an agent's `btw` stopped waiting goes to that
  agent as a message, delivered as above.
- **The hub** keeps people, laptops and messages for people who are offline in its store, routes messages, and
  passes presence between laptops. It logs events, never the text of a message, a question or an answer.
- **Text from others** (names, titles, branches, messages) loses terminal escape codes, control characters and
  invisible characters, at the hub and on each laptop, before anything prints it or hands it to an agent.
- **Updates.** The admins choose how laptops follow the hub's version: on their own while no agent is busy, when
  each person decides, or never; they can also refuse versions older than one they name. Each person can set their
  own laptop to `ask` or `off`. A refused laptop updates itself anyway, unless its person chose `off`. A laptop
  checks the release signature and the download's checksum, never moves to an older version, and goes back to its
  previous version if the new one doesn't reach the hub within a minute. A Homebrew install updates through
  Homebrew, which keeps no previous version: `brew reinstall` brings back one that fails. A Nix install updates through
  its configuration. The first time murmur's background process starts on a new version, it sets up again the
  coding tools join connected, so their hooks and MCP server are what that version needs, and leaves the others
  alone. A session already running keeps the hooks it loaded when it started: restart it to give it the new ones.

[architecture.md](architecture.md) goes further.
