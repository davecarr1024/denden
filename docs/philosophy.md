# Why Denden

A project should keep working when I close the conversation that started it.
I want to come back, see which ideas held up, answer the question that
unblocks the next piece and leave again. I care about getting to choose the
question, set the constraints, decide what is worth doing and enjoy the result.

Coordinating agents showed how much work disappears into a session. A reviewer
dies. Which revision did it see? What did the last reviewer find? Who will
start another, and can I afford to pay twice? If every answer requires the
same session to survive, I have to run the system myself.

Denden puts that work into [tasks](design.md#the-contract-rule). A review and
a question for a person both need a durable request, an answer and evidence.
One set of rules for submitting, waiting, retrying and accounting is enough.
A small model, a larger one, a program, a person or a group of other tasks can
stand in for each other only when they meet the same obligations. The work
keeps its meaning, authority and checks when the implementation changes.

The pleasure in building a small computer, language, solver or railway
simulation is finding the few rules that explain what happens and watching
them interact. Here, what moves through the machine is useful work. A model
can suggest a plan. The scheduler knows what else is waiting, whose turn it
is and whether the money is there. Stored versions, links and sources let one
project use what another learned after everyone who worked on it has gone.

Denden is meant as an operating system for knowledge work, and its first application is
developing Denden. The tasks, the scheduler, the policies and the accounts below that application
should not need to know what a pull request, a recipe or an incident is. A second application, as unlike
software as possible, will test that. What both need is drawn out when the second one shows its value, and
not in advance.

## Developing Denden With Denden

The first test was finding claims that had gone stale. The next is all the work
it took to get that check built. Give Denden one job now done by hand. Pick a
real change, follow it through failure and recovery, and leave a result that
someone else can check. Keep the coordination outside Denden visible until
Denden takes it over. The [roadmap](roadmap.md#roadmap-the-goal) says
what will count.

Use what happened to choose the next small step. If I am stuck, find what
blocks progress, bring back earlier work, try a different approach, or ask me
to settle a tradeoff. Let independent work go on. Often the best result is a
smaller change or a reason to stop. A proposed improvement needs a comparison
with what it replaces and a way back. I decide whether to keep it.

## Keeping What Works

Denden adapts to what already works for a person. Before it builds something
for a habit, it finds out what the person does today and why that has lasted.
It keeps that part and takes over the work around it. This never loosens an
approval or a rule of security.

## Den

The name Denden comes from Den Den Town, the electronics and hobby district in
Osaka. Den, the copy I use, brings to mind a bear's cave or a small basement
bar in Osaka. I can drop in whenever I like. It should be pleasant to leave
open, busy when I have a lot going on and quiet when I want to save resources.
It is a little machine that belongs to me, and not an enterprise product.

A model railroad makes it easy to see what a single signal holds up. A circuit
diagram shows where a value goes. A debugger lets me follow it back, and a
city simulation shows whole districts changing as demand shifts. The
machinery underneath is disciplined, and what it does together is lively. I want to see
that, and even leave it open on a second screen. So every light, line and movement must
come from something recorded, and I should be able to point at any of them and find out
why it changed. The [pages](watching.md) start with a few such signs, and the
[world view](v2.md#the-world-view) says how the rest should look.

## What I Do Not Want Denden To Become

- A framework of prompts waiting for a use, or an agent whose decisions I
  cannot inspect. A claim of success needs a test or explicit evidence and
  an honest account of what is uncertain.
- A second control system for every new use. Try the ordinary task first.
  Keep a new abstraction only when it makes the working system smaller.
- A machine that keeps inventing work, interrupting me, or spending money.
  I choose the direction, the limits and the acts that need my approval.
- Merely a system for developing Denden.
- More infrastructure than one person can use and recover. Reliable storage,
  restart, backup and upgrades earn their place through daily use.
- A project forever preparing to become useful. Each change should leave
  something I can run, inspect or rely on.

## Sources

This condenses my longer texts on origins, philosophy, visual identity, and
development after v1, which the history of this directory keeps. Other people may
find Denden useful too: see [sharing it](ideas.md#sharing-it).

- [Original concept](https://github.com/davecarr1024/davecarr1024/blob/main/future-project-designs/denden-origin.md) — the original architectural exploration.
- [Developer record philosophy](https://github.com/davecarr1024/davecarr1024/blob/main/developer-record/project-philosophy.md) — the broader intellectual tradition from which Denden emerged.
