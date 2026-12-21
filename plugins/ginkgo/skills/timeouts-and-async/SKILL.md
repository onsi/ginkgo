---
name: timeouts-and-async
description: Use when you need to make a spec interruptible or give it a deadline, or test async behavior: SpecContext, NodeTimeout/SpecTimeout, Eventually/Consistently, defer GinkgoRecover() in goroutines.
---

# Timeouts, interruptible nodes, and async testing

Builds on the failure model (→ `ginkgo:overview`): failure is a panic Ginkgo recovers, and a goroutine that fails needs `defer GinkgoRecover()`. Docs: <https://onsi.github.io/ginkgo/#spec-timeouts-and-interruptible-nodes>.

## Interruptible nodes: take a context, honor cancellation

A setup or subject node becomes **interruptible** simply by accepting a `SpecContext` (or plain `context.Context`) — Ginkgo supplies one automatically:

```go
It("likes to sleep in", func(ctx context.Context) {
  select {
  case <-ctx.Done(): return        // honor cancellation and exit promptly
  case <-time.After(time.Hour): ...
  }
}, NodeTimeout(time.Second))
```

On timeout or interrupt, Ginkgo **cancels the context** to tell the node to stop. Pass `ctx` down into every blocking call (`libraryClient.SaveBook(ctx, book)`, `exec.CommandContext(ctx, ...)`) so the cancellation actually propagates. Only setup/subject nodes are interruptible — **container nodes are not** (they run at construction time).

- **`ctx.Deadline()` does NOT report the node's deadline.** Ginkgo manages cancellation timing itself (to snapshot a progress report first), so it does not use a `WithDeadline` context. Trust `<-ctx.Done()`, not `Deadline()`.
- `SpecContext` satisfies `context.Context`; you may wrap it (`context.WithValue`) and Ginkgo still cancels the result.

## The timeout decorators (full reference → `ginkgo:decorators`)

| Decorator | Scope |
|---|---|
| `NodeTimeout(d)` | Deadline for **one** interruptible node. |
| `SpecTimeout(d)` | Deadline for the whole spec lifecycle — **`It` only**. |
| `GracePeriod(d)` | How long Ginkgo waits after cancelling before leaking the node. |

- **`SpecTimeout` can only be more lenient than a node's `NodeTimeout`** — it caps the sum of all nodes (`BeforeEach`+`It`+`AfterEach`); a per-node `NodeTimeout` inside it is always more stringent.
- **Cleanup still runs after a timeout.** When `SpecTimeout` fires, Ginkgo cancels the current node, runs any `DeferOnFailure` callbacks (not bound by the expired `SpecTimeout`), then runs `AfterEach`/`AfterAll`/`DeferCleanup` (each under its own `NodeTimeout`/grace). The timeout is a "mark failed" threshold, not a hard kill.
- **A node that ignores cancellation is "leaked," not killed.** After the grace period Ginkgo gives up waiting and moves on. Always make blocking code respond to `ctx.Done()`. Ginkgo identifies the leaked node's goroutine and handles its late calls:
  - A failure from the node, or a goroutine it started directly, no longer counts against the running spec. Ginkgo emits the first such failure per leaked node as a warning; a failure during its grace period is reported as an additional failure of the leaked node.
  - A `DeferCleanup` from the node (or such a goroutine) is queued and runs at the end of the suite; a `DeferOnFailure`, or a `DeferCleanup` after the queue has run, runs at once.
  - Before running the queue Ginkgo waits for still-running leaked nodes, each up to its grace period, never past `--timeout`, and not after an interrupt.
  - Limits: goroutines further down aren't followed (their failures still fail the running spec); only the first late failure per leaked node is reported; `AddReportEntry` and other global callbacks still land on the running spec; if Ginkgo can't identify the goroutine, a late `Fail` can hit a later spec.
- `DeferCleanup`/`DeferOnFailure`/`DescribeTable` entries are interruptible too — give the cleanup/entry func a `ctx` first arg; don't capture and reuse the *parent* node's `ctx` (it's already cancelled by cleanup time).

## Interrupting the whole suite

- **`ginkgo --timeout=DURATION`** — suite-wide budget across *all* suites (default `1h`).
- **`Abort("reason")`** — end the suite immediately from within a spec (programmatic interrupt).
- **`SIGINT`/`SIGTERM` (`^C`)** — interrupt: cancel the current interruptible node, run its cleanup + reporting nodes, skip the rest, exit failed with the reason `Interrupted by SIGTERM` or `Interrupted by User` (`SIGINT`). **Escalation: a 2nd interrupt skips cleanup (still runs reporting); a 3rd bails immediately.** To inspect a suite *without* stopping it, send `SIGINFO`/`SIGUSR1` for a progress report → `ginkgo:debugging-failures`.
- **A signal that reaches only the `ginkgo` CLI** interrupts the running suites too, but not processes your specs started: stop them in cleanup → `ginkgo:ci`, which has what the CLI does, and the exit status.

## Async assertions: Eventually / Consistently

Use Gomega's `Eventually` (polls until the matcher passes or it times out) and `Consistently` (polls and requires the matcher to hold the whole interval — the way to assert something *doesn't* happen). Three input shapes: bare values (channels, `gbytes`), functions returning `(value[, error])`, and functions taking a `Gomega`.

```go
It("publishes a book", func(ctx SpecContext) {
  buffer := gbytes.NewBuffer()
  c := publisher.Publish(ctx, book, buffer)              // pass ctx so it cancels cleanly
  Eventually(ctx, buffer).Should(gbytes.Say(`Publish complete!`))
  var result publisher.PublishResult
  Eventually(ctx, c).WithTimeout(time.Second).Should(Receive(&result)) // poll, don't <-c
}, SpecTimeout(time.Second*30))
```

**Propagate the spec deadline into the poll** with `.WithContext(ctx)` or the positional `Eventually(ctx, ...)` so a node timeout/interrupt makes the `Eventually` exit immediately instead of running its own clock. Gomega also **auto-injects** the context and `.WithArguments(...)` into a polled function whose first params are `(ctx)`, so `Eventually(client.Connect).WithContext(ctx).Should(Succeed())` works (pass the method *reference*, not `client.Connect()`).

### Assertions inside the polled function — use `g`, never global `Expect`

Pass a function taking `func(g Gomega, ...)` and assert with **`g.Expect`** so a failed poll *retries* instead of failing the spec outright:

```go
Eventually(func(g Gomega, ctx SpecContext) {   // g Gomega must be first
  messages, err := gmail.Fetch(ctx, jane.EmailAddress)
  g.Expect(err).NotTo(HaveOccurred())
  g.Expect(messages).To(ContainElement(WithTransform(subjectOf, Equal(want))))
}).WithContext(ctx).Should(Succeed())          // Succeed() = "no failures in the func"
```

**Using the global `Expect` inside an `Eventually` defeats the retry** — the first failure calls `Ginkgo`'s `Fail` and the spec dies with no second attempt. The local `g` lets `Eventually` catch and re-poll.

## Goroutines: the two rules that bite

```go
It("repaginates", func() {
  done := make(chan any)
  go func() {
    defer GinkgoRecover()                 // RULE 1
    Expect(book.SetFontSize(28)).To(Succeed())
    close(done)
  }()
  Eventually(done).Should(BeClosed())     // RULE 2: poll, don't block on <-done
})
```

1. **Any goroutine that may call `Fail` or a Gomega assertion needs `defer GinkgoRecover()`.** Ginkgo can't recover a panic raised on a goroutine it didn't start — without this, one failed assertion crashes the *entire suite*. (Ginkgo's crash message reminds you.)
2. **Don't block the spec on a channel fed by a failing goroutine.** If the goroutine fails before `close(done)`, a bare `<-done` blocks until the node *times out* instead of reporting the real failure. `Eventually(done).Should(BeClosed())` lets the failure surface immediately.

## See also

- Decorator reference (`NodeTimeout`, `SpecTimeout`, `GracePeriod`, `PollProgressAfter`) → `ginkgo:decorators`
- Progress reports for a hanging spec, and diagnosing a timeout from the JSON report → `ginkgo:debugging-failures`
- `--timeout` in a CI config, and what a CI signal does → `ginkgo:ci`
