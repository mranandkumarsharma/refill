# How Refill works, and why

## The idea in one line

**The AI talks. The database decides.**

A language model is good at reading "itne mein nahi hoga, 25 chahiye". It is
not good at being certain that one job was promised to one person. So the model
never gives anyone a place. It can only ask for one.

## What happens

1.  **The note.** The manager speaks or types. The model picks out the job, how
    many people, and the day. Refill finds the last job of that kind and shows
    the terms. Nobody is messaged until the manager says yes.
2.  **Who is asked.** Plain rules, in SQL: same role, a shift they work, close
    enough, and a last pay the job can match. Nearest first, 40 at a time. No
    scores.
3.  **The chats.** For each reply the model sees the job's facts and that one
    chat, and picks one action: accept, decline, withdraw, ask for pay, needs
    time, answer, ask again, or hand over to a person.
4.  **The checks.** Before anything is done, code checks the model (below).
5.  **The places.** Each place is a row in the database. Someone who says yes
    gets an open row and an interview time, or joins the waiting list.
6.  **The interview room.** Made in the same step as the place, so there is
    never one without the other. The manager sees the resume beside the video.
    The candidate gets a private link, and sees the job instead. If the
    interview is off, the link stops working.
7.  **The group.** Everyone messaged shares one open chat with the manager and
    Arya. She answers questions about the job there. Pay, places and interviews
    are only settled in private chats: a "yes" in the group changes nothing.
8.  **The manager.** Agrees or refuses higher pay, one question at a time, and
    decides who is hired. They can tell Arya to hire or cancel someone by name,
    to interview more people, or to stop. Or step into any chat themselves.

An **extra interview** lets the manager see more people than there are places.
Those people are told that no place is promised. If a place opens, it is theirs
first, at the same time.

## The checks on the model (`internal/lang/agent.go`)

| Risk | What the code does |
|---|---|
| It hears yes when they said no, or asked for more | Plain rules read the reply too. If they disagree, the person is asked again. A short, clear no is taken as a no |
| It hears no when there was a yes in the reply | Asked again, so nobody keen is lost |
| It invents a pay figure | A message with a number that isn't in the job is thrown away |
| It says "you're hired" | Promise words are blocked. Every message that binds the store has fixed text |
| A person tries to trick it | Their words can only lead to one of the eight actions. None of them changes the pay or gives a place |
| It misreads the manager | A yes only counts for the terms on the screen. Hiring needs a name they said. Agreeing to higher pay needs a clear yes. If not, Arya asks for the button |
| It tells the manager something untrue | It is given the facts from the database. An answer with a figure that isn't in them, or that claims something was done, is replaced with the plain status. A misspelt name is put right |
| It rejects the wrong person | A no can't be taken back, so it needs a plain word ("cancel") and a name. "Don't hire Asha yet" isn't one. Otherwise Arya asks |
| It says it is doing something it isn't | Sentences like "I'll keep looking" are cut from replies. Only an action does anything |
| A stray "no" costs someone their place ("No questions, see you Monday") | Read by the rules alone, only a plain no or "I can't come" gives a place back. Otherwise she says it is still theirs, and how to cancel |
| "Ok, let me think" is taken for a yes | A yes with a word of doubt in it is not a yes. They are told to take their time, or asked again |
| Someone talks it into cheating the others | In the group, an answer about fees, bank details, links or a cancelled job is thrown away. This is a list of words, so it is not complete. What candidates write reaches it on one line, so it can't pass for the manager's words |
| It tells the group something private | In the group it is given the job and what was said there, and nothing from the private chats |
| It is slow | It reads in its own loop, so decisions never wait for it |
| It is down | The rules take over, and unclear replies go to the manager |

## The video call

It is WebRTC: the two browsers connect straight to each other, and the server
only introduces them. So a call carries on when the server is killed. This
works on one computer today. For a candidate on their phone it needs a public
address with HTTPS, a TURN server for strict networks, and logins.

## Arya's voice

Kokoro, an open model (Apache 2.0), makes the speech on this machine. It needs
Python, so it runs as a small helper that the server starts and stops, and it
takes about 0.4 GB. If it isn't installed or fails, the browser's own voice is
used. What she says is the text on the screen, with dates and pay written out.

## Surviving a crash (`internal/engine/engine.go`)

-   **Every step is one transaction.** Giving a place and queuing the message
    that says so are saved together, or not at all.
-   **Messages go through an outbox.** A message is saved first and sent after.
    If the server dies in between, it is sent again with the same key, and the
    phone network drops the repeat.
-   **Replies work the same way round.** Each is saved once by its ID, then
    marked as read. Dying in between means it is read again, and ignored.
-   **Nothing is kept in memory.** After a restart, the engine looks at the
    database and does the next thing.

This is the outbox pattern. It is well known; I didn't invent it.

## How I know it works

-   A full request has 826 points where it could crash. A test crashes at every
    one, restarts, and checks that the ending is the same.
-   Another test runs 60 requests with random crashes, 2,204 in all.
-   Another sends real `SIGKILL`s to the real program, eight times.
-   In another, twelve people say yes to one place at the same moment, with two
    servers working on the same data. One of them gets it.
-   After every step, a check looks at what people were **told**, from the
    outside: never more promises than places, nobody invited twice.
-   I broke the engine on purpose in three ways, and the tests caught each one.

(826 and 2,204 are for the version and scenario tested on 26 December 2026.)

## How good is the model?

`qwen3.5:9b`, running on a laptop, on 73 replies, 132 manager's messages and 38
group messages labelled by hand:

| | Model and checks | Rules alone |
|---|---|---|
| Replies used while tuning | 51 of 53 | 13 of 53 |
| **Replies kept back** | **20 of 20** | **4 of 20** |
| Manager's messages used while tuning | 105 of 109 | 49 of 109 |
| **Manager's messages kept back** | **21 of 23** | **13 of 23** |
| Group messages used while tuning | 21 of 22 | 7 of 22 |
| **Group messages kept back** | **15 of 16** | **10 of 16** |
| Gave a place to someone who hadn't said yes | 0 | 0 |

These were measured on 25 December. The rules have changed since. The changes
don't touch these messages: whatever the model answers, all of them are read as
before. It takes about 2 seconds a reply, two at a time. These are small sets, and
the messages were written for the test, not taken from real people.

## Against calling down the list

In 200 simulated requests, both methods always filled both places. Refill
typically took 10 minutes and a person calling took 19. The people, their
reply times and the length of a call are all assumptions. The honest claim is
**"nobody spends 19 minutes on the phone"**, not "twice as fast".

## Bugs, and what they taught me

1.  **Queue jumping.** When someone cancelled, a person who happened to reply
    at that second got the place, ahead of two people already waiting. I saw it
    in a screenshot. My first test for it passed with the bug still there,
    because it never made the two things happen at once. The second one did.
2.  **The model held up decisions.** Reading and deciding shared one loop, so
    when replies came faster than the model could read, the screen seemed
    frozen. Now they are separate, and a test uses a model that never answers.

3.  **A "yes" froze everything.** The model read it rightly, but also copied
    the day off the screen as "Mon 28 Dec". The date code only knew names like
    "Monday", so it looked for that day forever, holding the lock that every
    other part needs. Now unknown days are refused, and nothing the model adds
    to a yes can change the terms.

4.  **She said things she wasn't doing.** Asked for better people, Arya wrote
    "I will keep messaging the bench". She wasn't. Now such sentences are cut,
    and she has real actions for it: extra interviews, and messaging more
    people when the waiting list runs out.
5.  **"Don't hire Fatima yet" nearly turned Fatima down.** My own change to
    catch more ways of saying "cancel" did that. The labelled messages caught
    it before anyone used it. Now a rejection needs plain words.

6.  **The model ate the laptop's memory.** Ollama said 8 GB, and it reached 27.
    It keeps old chats next to the model and lets them pile up, and I had asked
    it to stay loaded for 30 minutes. Now Refill checks the size every second,
    and has the model reloaded before it grows too big. In a full demo run it
    peaked at 12 GB. It is unloaded on Ctrl-C, or after 5 minutes without use.

7.  **"Say stop the request", and then it didn't.** I had hired everyone, so
    the request was over. The model still asked if I wanted to stop it, but the
    code that carries out the order only ran during a request. So it asked
    again, for ever. Now a test goes through every phase and every action the
    model can choose, and checks that whatever Arya tells you to say works. It
    found a second way into the same loop that I hadn't seen.

8.  **"No, I want the salary to be 20000."** She said it couldn't change,
    though nobody had been messaged. I had only ever tested that rule on a
    running request. Looking closer, "20 thousand" could also be read as 20
    people, and a candidate's "25 km" as a demand for 25,000. Now the job, the
    number, the day, the shift and the pay can all change until the manager
    says yes, and she shows the new terms each time.

9.  **Twenty people by tomorrow stopped everything.** A day had 16 interview times.
    After that, two people ended up with the same empty one. The database refused,
    as it should, and the engine tried the same step again for ever. Nobody else's
    reply was read. It could also book a time that had already gone by. No test had
    filled more than two places. Now there is always another time, and a test asks
    for 20 people and 10 extra interviews, at five times of the day.

## What it does not do

-   Read real resumes. The people and their resumes are invented. A real one
    would come from the application.
-   Judge anyone in the interview. There is no recording, score or summary.
-   Send real messages, or connect to WhatsApp or a phone line.
-   Change the pay or terms of a request that is running.
-   Check consent, opt-outs or quiet hours. Real use needs all three first.
-   Serve more than one store, or have logins. It runs on one machine.
