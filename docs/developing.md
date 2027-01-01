# Developing A Change

`DevelopChange` goes from my request to an open pull request whose head passed the
check, and was reviewed. It works in rounds, and each step is a task:

1. `WriteChange` in the first round, and `FixChange` afterwards, returns a patch: the
   whole change against the base of the request. If `main` has moved, a repair is brought
   up to it before it is published, so that it is not checked twice.
2. `PublishChange` makes a head of it, and `CheckChange` returns GitHub's verdict on
   exactly that head. A failed check is a value, because a failed task would stop
   everything that depends on it.
3. `NextStep` has a head that passed [reviewed](design.md#reviews) twice, and opens the
   pull request if no finding is blocking. Then it asks for it to be
   [landed](design.md#landing-ordinary-changes). Otherwise it submits the next round. So it does,
   if a round is left, for a finding ranked *should fix* in a file of the change, because
   asking for it later costs a change of its own. That is after the first review, and after
   the second if only one finished round or update led to it and the owner has not answered,
   so some second reviews get no such round, and no later one does. If that round fails or
   repairs nothing, the head before it goes on. The fixer is shown the patch, the cleaned log
   of the check, and the findings that are more than minor.

**Everything a round knows is in its input,** the finished rounds included, so an
attempt that starts over decides the same. No worker is held while a check runs
elsewhere in the tree, and a worker that stops loses no patch that was paid for.

**It stops** at the last round, or when a fix changed nothing, after the second check
described below. Its value says why, unless a
head passed the check: the latest one that did is opened, whatever became of the repairs
after it, because the `NextStep` that saw it pass waits for them. If a repair failed
outright, the value says why in `repair_failed`. Its `rounds` then go up to the first one
after the opened head, although later ones may have been tried. There are five rounds
unless I ask for another number, up to six, which is what a tree has room for. A request that
began with three by default keeps three.

**It also stops when the cap cannot pay for a repair.** Then no further round is started, also
not for a finding, a conflict or what the owner asks for, and the rest goes as when no round is
left. The price is the least that an attempt to write or fix has set aside for the request, and
what is left is the cap less what attempts have reported that they cost, and less what was set
aside for one that ended without saying. What is set aside for an attempt that still runs is not
taken off, because it can come back. The round also starts where a
writer was free, or none has made an attempt. A writer that has made no attempt for the request
is not counted in the price. Without a head that passed, the request
fails at once as *budget exhausted*, and names the head and the price. Where the owner asked for the
repair, `repair_failed` says so.

**It keeps up with `main`.** If `main` has moved, `NextStep` has the patch brought up to it
before a head is reviewed, and again before a head without a blocking finding is opened.
The new head is another commit, so it is checked and reviewed like any other, in the same
round. That happens twice at most. After that the head is opened as it is, on its old base,
and a person decides. The same happens if the new head comes to nothing, so what passed is
not lost. So several changes can be under way at once, and usually all of them land.

**If both changed the same lines,** and a round and an update are left, the fixer repairs
it. `UpdateChange` is asked once more to keep the conflict, and that patch is published,
because a repair starts from the files of a published head. No check is waited for:
`NextStep` goes on from a failed verdict of its own, whose log names the files and says to
keep both changes and remove every marker. This uses an update, and the repair a round.
The result is checked and reviewed like any other. A head that holds markers is never
checked for a verdict, brought up to a newer `main`, or opened, also if the fixer leaves
them or only some of them. If the repair comes to nothing, a head that passed before is
opened as above. The same holds without a round or an update left, or if the conflict
cannot be shown with markers.

A head that fails the check with a round left goes to the fixer at once, because the repair
is brought up anyway. The failed head itself is brought up, without a repair, only if the
fixer changed nothing, because then the fault may not be the change's, or if no round is
left, because that costs no paid work and is the last chance. A repair can also fail because
`main` published a contract while its check ran. The new head is checked in the same round,
and uses one of the two updates. If neither remains, `main` has not moved, or the patch does
not fit and its conflict cannot go to the fixer as above, the usual stopping rules apply.
A failed head has nothing to fall back on, so if the new one ends without a value, so does
the change.

**A check can fail by chance.** If the fixer changed nothing and there is no newer `main` to
bring the head up to, `NextStep` has [the same head checked once more](design.md#publishing),
and goes on from that verdict. A head that then passes goes the way of any other: it is
reviewed, opened, and offered for landing, and its pull request links to the run that failed.
[Landing](design.md#landing-ordinary-changes) wants every run to have passed, so a person
lands it. If it fails again, the change stops as above. This happens once for a change, counts
as no round, and costs no paid work. A head that the fixer changed is not checked twice.

**Findings are advice.** The fixer judges each of them, and says in its explanation which
it did not follow, and why. If it follows none, the change is opened as it is, and the same
head is not reviewed again. The value of `DevelopChange` holds the last review of the head
that was opened, so whoever lands it sees what is still open. A review that fails, such as
for its size, is noted there and stops nothing. One that nobody can take on, because no
reviewer runs or its plan is at its limit, makes the change wait. `-no-review` does without.

**Size counts.** The fixer is told how many lines the change adds and removes now, without
`gen/`, where that is known. Before it adds more, it is
to look for a simpler way that does the whole request, also by taking out what an earlier
repair added. A finding that is not blocking, and not from a person, it leaves if the repair
costs more than it is worth, and says so. If the head failed or a finding is blocking, and no
change of a fitting size can do what is asked, it is to decline the whole change, with
*Decline the whole change* as its title, and say how to ask again more simply. The repair then
fails as not possible with the fixer's words, unless what it edited is refused first. An earlier
head that passed the check is still opened as a pull request, with what was found. Where it may
not decline, edits that come under that title keep the title of the change. No number of
lines is a limit.

**A patch repeats its request,** and the contract refuses one that does not, so a
writer cannot widen what it may change.

**Writing.** A worker with `DENDEN_WRITE=claude` offers `WriteChange`, `FixChange`, and a
[second opinion](design.md#reviews), one task at a time. Den runs
[two of them](design.md#den-and-backup). To write, it opens a workspace of its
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

**Deleting.** Either writer deletes a file by leaving it with no content at all, so a rename is a
deletion and a new file. A file that has contents in the head and none afterwards is deleted in
the patch, and a new file without any is left out. One that was empty already stays, as does one
with only white space or a comment. Files of `gen/` are left to the generator. The write rules
hold for a deletion as for an edit. A program that comes back has the mode that it had in the
base, and a file that was empty there can come back empty, or be emptied again by a repair. The
limit on the number of files counts what is left after the deletions. For a repair, the writer with tools,
which has only the files of the head, is also given the patch as a diff, without `gen/`, if
that is at most 512 KiB and holds nothing like a credential. Otherwise it is given the parts that delete
files, as far as they fit and hold nothing like one, and the names of the others.

**Writing by answering.** When [selected by the scheduler](design.md#choosing-an-implementation),
the Codex worker can answer a question with new files and changes to the ones it is shown. It has no
editing tools. The question lists the files of the commit, without `gen/`, and includes
complete those that the request or its permissions name by path, those of a patch under
repair, and the agent guide, README, decisions, design and roadmap where present. A repair includes
the earlier patch, check log and findings. At most 32 named files fit, and the question
and answer each have a limit of 512 KiB. A named file that does not fit defers the
attempt without asking a model. An answer reporting insufficient material also defers it,
keeping the reported cost and what the writer said was missing. A repair with nothing to fix can return the incoming patch.

Beside the Go files among them it is given the tests in the same directories, as far as
they fit and hold nothing like a credential, to read and not to change. It is told which
were left out. It also gets, as far as they fit, the names that the other Go files of those
directories declare, so that a new name does not clash with one. That list may be
incomplete, and GitHub's check still decides.

It can change the files that the request, its permissions, or the patch name, and add new
ones, but not change a document that it was shown only as a guide. It deletes a file by giving it
empty contents. A file that an earlier patch deleted is not among those it is shown, because the
patch holds all that was in it.

A change to a file is its complete new contents, or a list of pieces to replace, so that a
long file need not be written out again. The writer is told to make each old piece a few
whole lines, and never a single common line such as a closing brace. Each must be in the file exactly once,
after the pieces before it. If one is not, the attempt is deferred and nothing is changed.
The patch that results is judged as any other.

A first write that lacks files of the commit may ask for up to 8 of them, once. It hands
off to a second write that is shown them as well and cannot ask again, under the same cap.
Names that cannot be shown are left out: files that are not there, are under `gen/`, are among
the guides, were shown already, would not fit or hold something like a credential, and any past
the 8th that can be. The others are taken in the order named, and at most 32 named files are read.
If one cannot be read for a passing reason, the attempt fails and may be tried again. If none can be shown, the attempt is deferred, and what it waits
for names the files that were asked for, unless a name holds something like a credential. A repair cannot
ask. The writer is told that guides cannot be asked for. A later attempt of the first write that
finds the second one checks the version of its contract, and refuses one that this program does
not take, without asking a model. The first write then waits, for a program that does.

A worker writes the contents as data and judges
the whole patch by the same rules as for Claude, including formatting and generation. It
refuses duplicate edits and known credential patterns. It never runs the returned code.

**A prescribed way is weighed against its purpose.** If the way that a request prescribes
would not do what the request is for, the writer or fixer is told to choose one that does,
and to say in its explanation, which the commit and the pull request carry, what was
prescribed, why it does not fit, and what it did instead. A limit that the request sets,
such as what not to add or change, still binds it: if nothing within the limits would do,
it is told to change nothing, and say why.

**It looks before it edits.** The writer and the fixer are told to check the tests that
bear on the change first, and to look for a simpler way to meet the whole request within
what they may write. One that is blocked is told to name in its explanation the specific
obstacle and the smallest useful follow-up. That drops no part of the request, and lifts
no limit or check.

**Go test setup.** The patch rules still refuse adding `TestMain` or `init` to any Go test
file, even a new file or one the request explicitly permits. Both writers are told to call
 a helper from each test that needs setup and register teardown with `t.Cleanup`. If that
cannot test the requested behavior, the writer explains why instead of moving startup code
into production or skipping a test.

**A limitation:** the contract's rule also looks at what Denden may write, so a stricter
policy changes the rule without a new version, against
the [contract rule](design.md#the-contract-rule). Two servers of different age can then judge one patch
differently. Nothing forbidden gets out, because the publisher applies its own current
policy to every patch.

**Asking for a change:** `denden change -cap DOLLARS REPOSITORY TEXT`, which pins the
newest commit. `-may-change` names an existing test or another protected file that the
request allows to change. If it names a file that Denden may never write, such as one of
the test harness, the writer fails the request before it asks a model, and says which file
and why.

**Not yet:** the reasons for not following a finding, and the obstacle and follow-up that a
blocked fixer names, are lost if the fixer changed nothing at all. A review that what is left of
the cap does not cover is still started, and waits, *held by budget*. It fails as
*budget exhausted* [once the cap can no longer pay for it](design.md#tasks-execution-rules).
A head that passed waits until then, and goes on to its pull request. Cancelling the request
meanwhile gives it up; cancelling only the round or the review that waits has it opened.

Code: `internal/develop`, `internal/workspace`, `.denden/project.json`.

<a name="looking-at-a-page"></a>
## Looking At A Page

Tests say what a page holds, not how it looks. The first look of this kind, at the page that
stops Denden, found its current tab out of sight on a phone and no picture before its name.

1. Start a copy from the change, with a database of its own: `make up`, or without containers
   `denden migrate` and `denden serve` with `DENDEN_DATABASE_URL`, `DENDEN_LISTEN_ADDR` and any
   `DENDEN_WORKER_SECRET`. The request box shows only if the program knows its commit.
2. Fill it with made-up data. Never copy anything from Den, whose pages hold private text.
3. Look at 390 by 844 and at 1280 by 800 pixels, in each state that changed and with
   everything open that a reader can open.
4. Compare it with a page beside it: tabs, name, box, times, and the space between things.

<a name="rehearsing-the-second-writer"></a>
## Rehearsing The Second Writer

Run `make test` with Docker and the [development tools](../AGENTS.md#checks).
For a shorter run against a disposable PostgreSQL database, set
`DENDEN_TEST_DATABASE_URL` to its connection URL and run

```sh
go test -count=1 -tags integration -run 'TestPhoneEnrollmentWaitsForBothReviewsAfterFallback|TestOneWriteSurvivesAClaudeQuotaRefusal|TestReviewerRegistersWritesIndependentlyOfServerPolicy' ./internal/develop ./internal/app
```

The phone example tries both a first write and a repair. It changes workers
after the refusal, repeats a finish whose reply was lost, and checks the
resulting commit. Codex reviews it afresh. That is still the same provider.
The example's project needs both reviews, so landing waits for Claude's opinion on
that commit. The tests use PostgreSQL,
a local repository, scripted answers and a stand-in for GitHub. They neither
use a subscription nor resume the live phone request.

See [server configuration and rollback](design.md#choosing-an-implementation)
before trying this with live subscriptions.

<a name="lessons-from-repairs"></a>
## Lessons From Repairs

The [design](design.md#knowledge) says what a lesson is and who gets one. Keeping and
giving are in `internal/publish/lesson.go`, which also reads the failed tests of a log for
the page of a request. The publisher looks every 30 seconds at the 100 requests that changed
last, and submits `KeepLessons` for a finished one that teaches something. So a request that
drops out of those while no publisher runs teaches nothing.

To see which lessons a writer had, read `lessons` in the input of its `WriteChange` or
`FixChange` task. The folder of a failed test is taken from the `FAIL` line that Go prints
below the tests of a package. If the end of a log no longer has it, only a patch with a
single file that is no test teaches a lesson.

<a name="pictures-of-the-pages"></a>
## Pictures Of The Pages

`TestTheWorldCanBePicturedInEachOfItsStates` draws the world view while Den is busy, quiet, empty, cut off,
waiting for me, and in trouble, on a phone and on a large screen. It runs only if `DENDEN_TEST_PICTURES`
names a folder by its full path, and puts the pictures there. If that folder does not exist, it fails.

```sh
mkdir -p /tmp/pictures && DENDEN_TEST_PICTURES=/tmp/pictures make test
```

All that they show is made up. Never take such a picture of the real Den, because
[whoever looks at them](design-reviews.md#looking-at-pages) finds them in a public place.

<a name="using-a-page-in-a-test"></a>
## Using A Page In A Test

A click, a wheel or a finger in a test has to go through the browser. An event that a script sends in the page
starts only the code of the page, and nothing that the browser does by itself, such as selecting text,
scrolling, or opening a link. So a test with such events passed while a drag on the map selected its text.

[`hand.go`](../internal/testkit/browser/hand.go) and `Tab.Drag` beside it are the hands: `Point`, `Click`, `Drag` and `Wheel` for the mouse, and `Tap`,
`Swipe` and `Pinch` for fingers, after `Phone` has given the tab a screen that is touched. `Middle` says where
something is, and `Arrives` waits for the page that a click leads to.
[`hand_test.go`](../internal/pages/hand_test.go) uses them, and has what a reader would notice:

| Check | What a reader would notice |
| --- | --- |
| `selectsNothing` | Text turned blue |
| `keepsPage` | The page scrolled or grew, although only the map was meant |
| `seesWhatRuns` | A running task is out of sight, or its name is too small or covered |
| `fits` | The page has to be moved sideways |

A new test opens the page with `inHand` as `onADesk` and `onAPhone`, uses it, and checks. New checks and tests
go beside these or into a new file there, which every request may do. `internal/testkit` is closed to Denden, so
a request that needs a new kind of hand names that as what is missing. A test waits for what it expects with `Wait`, and
never for a time. Run it a few times with `-race -count=10`, because one that fails now and then holds up everybody.
