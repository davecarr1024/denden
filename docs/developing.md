# Developing A Change

`DevelopChange` goes from my request to an open pull request whose head passed the
check, and was reviewed. It works in rounds, and each step is a task:

1. `WriteChange` in the first round, and `FixChange` afterwards, returns a patch: the
   whole change against the base of the request. If `main` has moved, a repair is brought
   up to it before it is published, so that it is not checked twice.
2. `PublishChange` makes a head of it, and `CheckChange` returns GitHub's verdict on
   exactly that head. A failed check is a value, because a failed task would stop
   everything that depends on it.
3. `NextStep` has a head that passed [reviewed](design.md#reviews) by both providers, and opens the
   pull request if no finding is blocking. Then it asks for it to be
   [landed](design.md#landing-ordinary-changes). Otherwise it submits the next round. So it does,
   but only after the first review, for a finding ranked *should fix* in a file of the
   change, because asking for it later costs a change of its own. The fixer is shown the
   patch, the cleaned log of the check, and the findings that are more than minor.

**Everything a round knows is in its input,** the finished rounds included, so an
attempt that starts over decides the same. No worker is held while a check runs
elsewhere in the tree, and a worker that stops loses no patch that was paid for.

**It stops** at the last round, or when a fix changed nothing. Its value says why, unless a
head passed the check: the latest one that did is opened, whatever became of the repairs
after it, because the `NextStep` that saw it pass waits for them. It is not landed if a
fixer said that the request [cannot be done](#developing-a-change). If a repair failed
outright, the value says why in `repair_failed`. Its `rounds` then go up to the first one
after the opened head, although later ones may have been tried. There are three rounds
unless I ask for up to six, which is what a tree has room for.

**It keeps up with `main`.** If `main` has moved, `NextStep` has the patch brought up to it
before a head is reviewed, and again before a head without a blocking finding is opened.
The new head is another commit, so it is checked and reviewed like any other, in the same
round. That happens twice at most. After that, or if both changed the same lines, the head
is opened as it is, on its old base, and a person decides. The same happens if the new head
comes to nothing, so what passed is not lost. So several changes can be under way at once,
and usually all of them land.

**Findings are advice.** The fixer judges each of them, and says in its explanation which
it did not follow, and why. If it follows none, the change is opened as it is, and the same
head is not reviewed again. The value of `DevelopChange` holds the last review of the head
that was opened, so whoever lands it sees what is still open. A review that fails, such as
for its size, is noted there and stops nothing. One that nobody can take on, because no
reviewer runs or its plan is at its limit, makes the change wait. `-no-review` does without.

**A patch repeats its request,** and the contract refuses one that does not, so a
writer cannot widen what it may change.

**Writing.** A worker with `DENDEN_WRITE=claude` offers `WriteChange`, `FixChange`, and a
[second opinion](design.md#reviews), one task at a time. To write, it opens a workspace of its
own and has Claude Code [change the files](design.md#first-model-provider), from the base or from the head
that failed. The patch is the whole difference from the base, judged by the write rules
of `internal/workspace`. Before that, each `.go` file outside `gen/` that the model changed
or added is formatted as `gofmt` does, if it parses, so that a slip in layout does not cost
a round. If the request names a contract file under `proto/`, the worker also has `buf`
make its code in `gen/` again, with its own list of plugins and not the repository's. If
an edit breaks the rules, `buf` does not start. If the contract files are wrong, that
code stays as it was, and the check says what is wrong. A refused or empty patch fails the
task at once, because asking the same again would most likely cost the same for the same
answer.

**A prescribed way is weighed against its purpose.** If the way that a request prescribes
would not do what the request is for, the writer or fixer is told to choose one that does,
and to say in its explanation, which the commit and the pull request carry, what was
prescribed, why it does not fit, and what it did instead. A limit that the request sets,
such as what not to add or change, still binds it: if nothing within the limits would do,
it is told to change nothing, and say why.

In a repair, changing nothing would keep the change and drop what the fixer says. So the
fixer says instead that it cannot be done, and the repair fails for insufficient
information, with its reason: the request does not give enough to be done. A head that
passed earlier is still opened, but not landed: `repair_failed` and the reasons of the
landing say why. The pull request itself does not, because its text is part of the commit
that was checked. `NextStep` goes by that reason of the failure and not by its words. A
repair that fails for another cause, such as a worker that cannot make the code of a
contract file, does not keep the head from landing. The fixer is also told to keep what the
explanation says about having left a prescribed way.

**A limitation:** the contract's rule also looks at what Denden may write, so a stricter
policy changes the rule without a new version, against
the [contract rule](design.md#the-contract-rule). Two servers of different age can then judge one patch
differently. Nothing forbidden gets out, because the publisher applies its own current
policy to every patch.

**Asking for a change:** `denden change -cap DOLLARS REPOSITORY TEXT`, which pins the
newest commit. `-may-change` names an existing test or another protected file that the
request allows to change.

**Not yet:** the reasons for not following a finding are lost if the fixer changed
nothing at all. A round that what is left of the cap does not cover is still started, and waits, *held by budget*, instead of ending with that reason. So does a review.
A head that passed waits with them, and cancelling the request gives it up; cancelling only
the round or the review that waits has it opened.
