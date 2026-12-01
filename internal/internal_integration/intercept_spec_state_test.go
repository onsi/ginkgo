package internal_integration_test

import (
	"os"
	"runtime"
	"time"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

// SkipIfEnvSet is the kind of helper InterceptSpecState exists to test
func SkipIfEnvSet(env string) {
	if os.Getenv(env) != "" {
		Skip(env + " is set")
	}
}

var _ = Describe("InterceptSpecState", func() {
	var state types.SpecState
	var failure types.Failure
	var gotResult bool

	BeforeEach(func() {
		state, failure, gotResult = types.SpecStateInvalid, types.Failure{}, false
	})

	intercept := func(f func()) {
		state, failure = InterceptSpecState(f)
		gotResult = true
	}

	// records a failure from a goroutine that has recovered, and so is done with the failer, by the time this returns
	failInGoroutine := func(message string) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer GinkgoRecover()
			Fail(message)
		}()
		<-done
	}

	interceptEntries := func(name string) []types.ReportEntry {
		var entries []types.ReportEntry
		for _, entry := range reporter.Did.Find(name).ReportEntries {
			if entry.Name == "InterceptSpecState" {
				entries = append(entries, entry)
			}
		}
		return entries
	}

	Describe("intercepting Skip", func() {
		BeforeEach(func() {
			success, _ := RunFixture("intercept skip", func() {
				It("A", func() {
					intercept(func() {
						Skip("skipped inside")
						rt.Run("unreachable")
					})
					rt.Run("after")
				})
				It("B", rt.T("B"))
			})
			Ω(success).Should(BeTrue())
		})

		It("returns the skip, lets the spec continue and pass, and does not affect other specs", func() {
			Ω(state).Should(Equal(types.SpecStateSkipped))
			Ω(failure.Message).Should(Equal("skipped inside"))
			Ω(failure.Location.FileName).Should(HaveSuffix("intercept_spec_state_test.go"))
			Ω(rt).Should(HaveTracked("after", "B"))
			Ω(reporter.Did.Find("A")).Should(HavePassed())
			Ω(reporter.Did.Find("B")).Should(HavePassed())
		})

		It("records the intercepted outcome as a report entry that is visible on failure or in verbose mode", func() {
			entries := interceptEntries("A")
			Ω(entries).Should(HaveLen(1))
			Ω(entries[0].Visibility).Should(Equal(types.ReportEntryVisibilityFailureOrVerbose))
			Ω(entries[0].Value.String()).Should(And(
				ContainSubstring("skipped"),
				ContainSubstring("skipped inside"),
				ContainSubstring(failure.Location.String()),
			))
			Ω(entries[0].Location.FileName).Should(HaveSuffix("intercept_spec_state_test.go"))
			Ω(reporter.ReportEntries).Should(HaveLen(1))
		})
	})

	Describe("intercepting Fail", func() {
		BeforeEach(func() {
			success, _ := RunFixture("intercept fail", func() {
				It("A", func() {
					intercept(func() {
						Fail("failed inside")
					})
					rt.Run("after")
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("returns the failure without failing the spec", func() {
			Ω(state).Should(Equal(types.SpecStateFailed))
			Ω(failure.Message).Should(Equal("failed inside"))
			Ω(rt).Should(HaveTracked("after"))
			Ω(reporter.Did.Find("A")).Should(HavePassed())
			Ω(interceptEntries("A")).Should(HaveLen(1))
			Ω(interceptEntries("A")[0].Value.String()).Should(ContainSubstring("failed inside"))
		})
	})

	Describe("intercepting a failed Gomega assertion and GinkgoT().Fatal", func() {
		var secondState types.SpecState
		var secondFailure types.Failure

		BeforeEach(func() {
			success, _ := RunFixture("intercept gomega", func() {
				It("A", func() {
					intercept(func() {
						Expect(1).To(Equal(2))
					})
					secondState, secondFailure = InterceptSpecState(func() {
						GinkgoT().Fatal("fatal inside")
					})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("intercepts both and the spec passes", func() {
			Ω(state).Should(Equal(types.SpecStateFailed))
			Ω(failure.Message).Should(ContainSubstring("Expected"))
			Ω(secondState).Should(Equal(types.SpecStateFailed))
			Ω(secondFailure.Message).Should(ContainSubstring("fatal inside"))
			Ω(reporter.Did.Find("A")).Should(HavePassed())
			Ω(interceptEntries("A")).Should(HaveLen(2))
		})
	})

	Describe("intercepting AbortSuite", func() {
		BeforeEach(func() {
			success, _ := RunFixture("intercept abort", func() {
				It("A", func() {
					intercept(func() {
						AbortSuite("aborting inside")
					})
					rt.Run("after")
				})
				It("B", rt.T("B"))
			})
			Ω(success).Should(BeTrue())
		})

		It("swallows the abort: the suite carries on", func() {
			Ω(state).Should(Equal(types.SpecStateAborted))
			Ω(failure.Message).Should(Equal("aborting inside"))
			Ω(rt).Should(HaveTracked("after", "B"))
			Ω(reporter.Did.Find("A")).Should(HavePassed())
			Ω(reporter.Did.Find("B")).Should(HavePassed())
			Ω(interceptEntries("A")).Should(HaveLen(1))
		})
	})

	Describe("when nothing is recorded", func() {
		BeforeEach(func() {
			success, _ := RunFixture("intercept nothing", func() {
				It("A", func() {
					intercept(func() { rt.Run("inside") })
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("returns a passed state, a zero failure, and records no report entry", func() {
			Ω(gotResult).Should(BeTrue())
			Ω(state).Should(Equal(types.SpecStatePassed))
			Ω(failure).Should(BeZero())
			Ω(rt).Should(HaveTracked("inside"))
			Ω(reporter.Did.Find("A")).Should(HavePassed())
			Ω(reporter.Did.Find("A").ReportEntries).Should(BeEmpty())
		})
	})

	Describe("the motivating example: testing a helper that calls Skip", func() {
		BeforeEach(func() {
			success, _ := RunFixture("intercept helper", func() {
				It("skips when the variable is set", func() {
					GinkgoT().Setenv("INTERCEPT_SPEC_STATE_TEST_VAR", "yes")
					s, f := InterceptSpecState(func() { SkipIfEnvSet("INTERCEPT_SPEC_STATE_TEST_VAR") })
					Expect(s).To(Equal(types.SpecStateSkipped))
					Expect(f.Message).To(Equal("INTERCEPT_SPEC_STATE_TEST_VAR is set"))
				})
				It("does nothing when the variable is not set", func() {
					s, f := InterceptSpecState(func() { SkipIfEnvSet("INTERCEPT_SPEC_STATE_TEST_UNSET_VAR") })
					Expect(s).To(Equal(types.SpecStatePassed))
					Expect(f).To(BeZero())
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("lets the helper be tested without skipping the spec that tests it", func() {
			Ω(reporter.Did.Find("skips when the variable is set")).Should(HavePassed())
			Ω(reporter.Did.Find("does nothing when the variable is not set")).Should(HavePassed())
		})
	})

	Describe("when a failure was recorded before the call", func() {
		BeforeEach(func() {
			success, _ := RunFixture("intercept after earlier failure", func() {
				It("A", func() {
					failInGoroutine("earlier failure")
					intercept(func() {
						Skip("skipped inside")
					})
					rt.Run("after")
				})
			})
			Ω(success).Should(BeFalse())
		})

		It("still fails the spec with the earlier failure, and returns only what happened inside", func() {
			Ω(state).Should(Equal(types.SpecStateSkipped))
			Ω(failure.Message).Should(Equal("skipped inside"))
			Ω(rt).Should(HaveTracked("after"))
			Ω(reporter.Did.Find("A")).Should(HaveFailed("earlier failure"))
		})
	})

	Describe("when a skip was recorded before the call", func() {
		BeforeEach(func() {
			success, _ := RunFixture("intercept after earlier skip", func() {
				It("A", func() {
					done := make(chan struct{})
					go func() {
						defer close(done)
						defer GinkgoRecover()
						Skip("earlier skip")
					}()
					<-done

					intercept(func() {
						Fail("failed inside")
					})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("keeps the first outcome", func() {
			Ω(state).Should(Equal(types.SpecStateFailed))
			Ω(failure.Message).Should(Equal("failed inside"))
			Ω(reporter.Did.Find("A")).Should(HaveBeenSkippedWithMessage("earlier skip"))
		})
	})

	Describe("when f panics with something other than a Ginkgo failure", func() {
		Context("with no earlier failure", func() {
			BeforeEach(func() {
				success, _ := RunFixture("intercept panic", func() {
					It("A", func() {
						intercept(func() {
							panic("boom")
						})
						rt.Run("unreachable")
					})
					It("B", rt.T("B"))
				})
				Ω(success).Should(BeFalse())
			})

			It("propagates the panic and the spec is reported as panicked with the original value", func() {
				Ω(gotResult).Should(BeFalse())
				Ω(rt).Should(HaveTracked("B"))
				Ω(reporter.Did.Find("A")).Should(HavePanicked("boom"))
				Ω(reporter.Did.Find("B")).Should(HavePassed())
				Ω(interceptEntries("A")).Should(BeEmpty())
			})

			It("reports the panic at the user's code, not inside Ginkgo", func() {
				Ω(reporter.Did.Find("A").Failure.Location.FileName).Should(HaveSuffix("intercept_spec_state_test.go"))
				Ω(reporter.Did.Find("A").Failure.Location.String()).ShouldNot(ContainSubstring("internal/suite.go"))
			})
		})

		Context("when f recorded an outcome before panicking", func() {
			BeforeEach(func() {
				success, _ := RunFixture("intercept wrapped panic", func() {
					It("re-panics a recovered skip with a wrapper", func() {
						InterceptSpecState(func() {
							defer func() {
								if e := recover(); e != nil {
									panic("wrapped panic")
								}
							}()
							Skip("inner skip")
						})
					})
					It("panics after a goroutine failure", func() {
						InterceptSpecState(func() {
							failInGoroutine("goroutine failure")
							panic("boom")
						})
					})
				})
				Ω(success).Should(BeFalse())
			})

			It("keeps the recorded outcome, as it would without InterceptSpecState: the first outcome wins", func() {
				Ω(reporter.Did.Find("re-panics a recovered skip with a wrapper")).Should(HaveBeenSkippedWithMessage("inner skip"))
				Ω(reporter.Did.Find("panics after a goroutine failure")).Should(HaveFailed("goroutine failure"))
			})
		})

		Context("when f exits the goroutine with runtime.Goexit", func() {
			BeforeEach(func() {
				success, _ := RunFixture("intercept goexit", func() {
					It("A", func() {
						intercept(func() {
							runtime.Goexit()
						})
						rt.Run("unreachable")
					})
				})
				Ω(success).Should(BeFalse())
			})

			It("is not intercepted: the spec is reported as panicked at the user's code", func() {
				Ω(rt).Should(HaveTrackedNothing())
				Ω(reporter.Did.Find("A")).Should(HavePanicked())
				Ω(reporter.Did.Find("A").Failure.Location.FileName).Should(HaveSuffix("intercept_spec_state_test.go"))
			})
		})

		Context("when f panics with nil", func() {
			BeforeEach(func() {
				success, _ := RunFixture("intercept panic nil", func() {
					It("A", func() {
						intercept(func() {
							panic(nil)
						})
						rt.Run("unreachable")
					})
				})
				Ω(success).Should(BeFalse())
			})

			It("is reported as panicked", func() {
				Ω(rt).Should(HaveTrackedNothing())
				Ω(reporter.Did.Find("A")).Should(HavePanicked())
			})
		})

		Context("when a failure was recorded before the call", func() {
			BeforeEach(func() {
				success, _ := RunFixture("intercept panic after failure", func() {
					It("A", func() {
						failInGoroutine("earlier failure")
						InterceptSpecState(func() {
							panic("boom")
						})
					})
				})
				Ω(success).Should(BeFalse())
			})

			It("reports the earlier failure", func() {
				Ω(reporter.Did.Find("A")).Should(HaveFailed("earlier failure"))
			})
		})

		Context("when it is a different Ginkgo error", func() {
			BeforeEach(func() {
				success, _ := RunFixture("intercept other ginkgo error", func() {
					It("A", func() {
						InterceptSpecState(func() {
							panic(types.GinkgoErrors.RerunningSuite())
						})
					})
				})
				Ω(success).Should(BeFalse())
			})

			It("is not intercepted", func() {
				Ω(reporter.Did.Find("A")).Should(HavePanicked("Rerunning Suite"))
			})
		})
	})

	Describe("when f recovers Ginkgo's panic and re-raises it", func() {
		BeforeEach(func() {
			success, _ := RunFixture("intercept re-panic", func() {
				It("A", func() {
					InterceptSpecState(func() {
						defer func() {
							if e := recover(); e != nil {
								panic(e)
							}
						}()
						Fail("failed inside")
					})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("is still intercepted: Ginkgo's panic is identified by its value", func() {
			Ω(reporter.Did.Find("A")).Should(HavePassed())
		})
	})

	Describe("timeouts and interrupts", func() {
		Context("when the node times out inside f", func() {
			BeforeEach(func() {
				success, _ := RunFixture("intercept timeout", func() {
					It("A", func(ctx SpecContext) {
						state, _ = InterceptSpecState(func() {
							<-ctx.Done()
						})
					}, NodeTimeout(100*time.Millisecond))
				})
				Ω(success).Should(BeFalse())
			})

			It("is not intercepted: the spec still times out", func() {
				Ω(state).Should(Equal(types.SpecStatePassed))
				Ω(reporter.Did.Find("A")).Should(HaveTimedOut())
				Ω(interceptEntries("A")).Should(BeEmpty())
			})
		})

		Context("when the suite is interrupted inside f", func() {
			BeforeEach(func() {
				conf.GracePeriod = 100 * time.Millisecond
				success, _ := RunFixture("intercept interrupt", func() {
					It("A", func(ctx SpecContext) {
						state, _ = InterceptSpecState(func() {
							interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
							<-ctx.Done()
						})
					})
				})
				Ω(success).Should(BeFalse())
			})

			It("is not intercepted: the spec is reported as interrupted", func() {
				Ω(state).Should(Equal(types.SpecStatePassed))
				Ω(reporter.Did.Find("A")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
			})
		})
	})

	Describe("DeferOnFailure", func() {
		BeforeEach(func() {
			success, _ := RunFixture("intercept and DeferOnFailure", func() {
				BeforeEach(func() {
					DeferOnFailure(rt.Run, "on-failure")
				})
				It("A", func() {
					InterceptSpecState(func() { Fail("failed inside") })
					rt.Run("after")
				})
				It("B", func() {
					InterceptSpecState(func() { Fail("failed inside") })
					Fail("failed outside")
				})
			})
			Ω(success).Should(BeFalse())
		})

		It("does not fire for an intercepted failure, but does for a real one", func() {
			Ω(rt).Should(HaveTracked("after", "on-failure"))
			Ω(reporter.Did.Find("A")).Should(HavePassed())
			Ω(reporter.Did.Find("B")).Should(HaveFailed("failed outside"))
		})
	})

	Describe("when InterceptSpecState drains between a goroutine's Fail and its GinkgoRecover", func() {
		BeforeEach(func() {
			success, _ := RunFixture("intercept between fail and recover", func() {
				It("A", func() {
					recorded, drained, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
					go func() {
						defer close(finished)
						defer GinkgoRecover()
						defer func() {
							// runs after Fail has recorded its outcome and before GinkgoRecover
							close(recorded)
							<-drained
						}()
						Fail("failed in goroutine")
					}()
					intercept(func() { <-recorded })
					close(drained)
					<-finished
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("does not record the goroutine's recovered Ginkgo panic as a second, panicking, failure", func() {
			Ω(state).Should(Equal(types.SpecStateFailed))
			Ω(failure.Message).Should(Equal("failed in goroutine"))
			Ω(reporter.Did.Find("A")).Should(HavePassed())
		})
	})

	Describe("when a goroutine fails while f runs", func() {
		BeforeEach(func() {
			success, _ := RunFixture("intercept goroutine failure", func() {
				It("A", func() {
					intercept(func() {
						failInGoroutine("failed in goroutine")
					})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("intercepts that failure too, as the failer is global", func() {
			Ω(state).Should(Equal(types.SpecStateFailed))
			Ω(failure.Message).Should(Equal("failed in goroutine"))
		})
	})

	Describe("calling InterceptSpecState in other run-phase nodes", func() {
		BeforeEach(func() {
			success, _ := RunFixture("intercept in setup nodes", func() {
				BeforeEach(func() {
					s, _ := InterceptSpecState(func() { Skip("skipped in BeforeEach") })
					rt.Run(s.String())
				})
				It("A", rt.T("A"))
			})
			Ω(success).Should(BeTrue())
		})

		It("works", func() {
			Ω(rt).Should(HaveTracked("skipped", "A"))
			Ω(reporter.Did.Find("A")).Should(HavePassed())
		})
	})
})
