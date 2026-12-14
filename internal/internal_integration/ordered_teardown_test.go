package internal_integration_test

import (
	"fmt"
	"time"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

// On a spec where a run-once scope ends, teardown unwinds the setup chain from the inside out, one layer at a time:
// each layer runs its after nodes, then the DeferCleanups registered by its own setup nodes, newest first.
var _ = Describe("Ordered teardown unwinds the setup chain", func() {
	// the suite from the docs: an outer OncePerOrdered BeforeEach, an outer BeforeEach, and an Ordered container with a BeforeAll
	labelledSuite := func(its ...string) func() {
		return func() {
			Describe("outer", func() {
				BeforeEach(rt.T("OPO-BE", DC("OPO-BE-DC")), OncePerOrdered)
				AfterEach(rt.T("OPO-AE"), OncePerOrdered)
				BeforeEach(rt.T("BE", DC("BE-DC")))
				AfterEach(rt.T("AE"))
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("BA-DC")))
					AfterAll(rt.T("AA"))
					AfterEach(rt.T("IAE"))
					for _, it := range its {
						It(it, rt.T(it, DC("IT-DC")))
					}
				})
			})
		}
	}

	It("tears down the last spec layer by layer, and the first and middle specs as usual", func() {
		success, _ := RunFixture(CurrentSpecReport().LeafNodeText, labelledSuite("first", "middle", "last"))
		Ω(success).Should(BeTrue())
		Ω(rt).Should(HaveTracked(
			"OPO-BE", "BE", "BA", "first", "IAE", "AE", "IT-DC", "BE-DC",
			"BE", "middle", "IAE", "AE", "IT-DC", "BE-DC",
			"BE", "last", "IAE", "IT-DC", "AA", "BA-DC", "AE", "BE-DC", "OPO-AE", "OPO-BE-DC",
		))
	})

	It("leaves the first and middle specs' teardown as it was", func() {
		success, _ := RunFixture(CurrentSpecReport().LeafNodeText, labelledSuite("first", "middle", "middle-2", "last"))
		Ω(success).Should(BeTrue())
		Ω(rt.TrackedRuns()[:21]).Should(Equal([]string{
			"OPO-BE", "BE", "BA", "first", "IAE", "AE", "IT-DC", "BE-DC",
			"BE", "middle", "IAE", "AE", "IT-DC", "BE-DC",
			"BE", "middle-2", "IAE", "AE", "IT-DC", "BE-DC",
			"BE",
		}))
	})

	It("tears down a single-spec Ordered container layer by layer", func() {
		success, _ := RunFixture(CurrentSpecReport().LeafNodeText, labelledSuite("only"))
		Ω(success).Should(BeTrue())
		Ω(rt).Should(HaveTracked(
			"OPO-BE", "BE", "BA", "only", "IAE", "IT-DC", "AA", "BA-DC", "AE", "BE-DC", "OPO-AE", "OPO-BE-DC",
		))
	})

	Describe("what an AfterAll can rely on", func() {
		type logger struct{ open bool }

		It("lets the AfterAll write to a logger an outer BeforeEach opened and an outer AfterEach closes", func() {
			var l *logger
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(func() { l = &logger{open: true} })
				AfterEach(func() { l.open = false })
				Context("ordered", Ordered, func() {
					It("A", rt.T("A"))
					It("B", rt.T("B"))
					AfterAll(func() {
						rt.Run(fmt.Sprintf("AA: logger open %t", l.open))
						if !l.open {
							F("the logger is closed")
						}
					})
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked("A", "B", "AA: logger open true"))
		})

		It("lets the AfterAll write to a logger an outer BeforeEach opened and closes with DeferCleanup", func() {
			var l *logger
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(func() {
					l = &logger{open: true}
					DeferCleanup(func() { l.open = false })
				})
				Context("ordered", Ordered, func() {
					It("A", rt.T("A"))
					It("B", rt.T("B"))
					AfterAll(func() {
						rt.Run(fmt.Sprintf("AA: logger open %t", l.open))
						if !l.open {
							F("the logger is closed")
						}
					})
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked("A", "B", "AA: logger open true"))
		})

		It("lets the AfterAll use a per-spec namespace an outer BeforeEach created and deletes with DeferCleanup", func() {
			namespaces := map[string]bool{}
			current := ""
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(func() {
					current = "ns-" + CurrentSpecReport().LeafNodeText
					namespaces[current] = true
					DeferCleanup(func() { delete(namespaces, current) })
				})
				Context("ordered", Ordered, func() {
					BeforeAll(func() {
						rt.Run("BA in " + current)
						DeferCleanup(func() {
							rt.Run(fmt.Sprintf("DC-BA: %s exists %t", current, namespaces[current]))
						})
					})
					It("A", func() { rt.Run("A in " + current) })
					It("B", func() { rt.Run("B in " + current) })
					AfterAll(func() {
						rt.Run(fmt.Sprintf("AA: %s exists %t", current, namespaces[current]))
						if !namespaces[current] {
							F("the namespace is gone")
						}
					})
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked("BA in ns-A", "A in ns-A", "B in ns-B", "AA: ns-B exists true", "DC-BA: ns-B exists true"))
			Ω(namespaces).Should(BeEmpty())
		})

		It("runs the last spec's own DeferCleanup before the AfterAll (#1284)", func() {
			serverRunning := false
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("ordered", Ordered, func() {
					BeforeAll(func() { serverRunning = true })
					It("A", rt.T("A"))
					It("B", func() {
						rt.Run("B")
						DeferCleanup(func() {
							rt.Run(fmt.Sprintf("DC-B: server running %t", serverRunning))
							if !serverRunning {
								F("the server is gone")
							}
						})
					})
					AfterAll(func() {
						rt.Run("AA")
						serverRunning = false
					})
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked("A", "B", "DC-B: server running true", "AA"))
		})

		It("runs the BeforeAll's DeferCleanup before the outer BeforeEach's, so it can use what that BeforeEach set up", func() {
			sessionOpen := false
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(func() {
					sessionOpen = true
					DeferCleanup(func() {
						rt.Run("BE-DC")
						sessionOpen = false
					})
				})
				Context("ordered", Ordered, func() {
					BeforeAll(func() {
						DeferCleanup(func() {
							rt.Run(fmt.Sprintf("BA-DC: session open %t", sessionOpen))
							if !sessionOpen {
								F("the session is closed")
							}
						})
					})
					It("A", rt.T("A"))
					It("B", rt.T("B"))
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked("A", "BE-DC", "B", "BA-DC: session open true", "BE-DC"))
		})
	})

	Describe("the shape of the setup chain", func() {
		It("unwinds nested Ordered containers one at a time, with the per-spec nodes between them in between", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("BE-0", DC("DC-BE-0")))
				AfterEach(rt.T("AE-0"))
				Context("outer", Ordered, func() {
					BeforeAll(rt.T("BA-1", DC("DC-BA-1")))
					AfterAll(rt.T("AA-1"))
					BeforeEach(rt.T("BE-1", DC("DC-BE-1")))
					AfterEach(rt.T("AE-1"))
					It("A", rt.T("A", DC("DC-A")))
					Context("inner", Ordered, func() {
						BeforeAll(rt.T("BA-2", DC("DC-BA-2")))
						AfterAll(rt.T("AA-2"))
						BeforeEach(rt.T("BE-2", DC("DC-BE-2")))
						AfterEach(rt.T("AE-2"))
						It("B", rt.T("B", DC("DC-B")))
						It("C", rt.T("C", DC("DC-C")))
					})
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"BE-0", "BA-1", "BE-1", "A", "AE-1", "AE-0", "DC-A", "DC-BE-1", "DC-BE-0",
				"BE-0", "BE-1", "BA-2", "BE-2", "B", "AE-2", "AE-1", "AE-0", "DC-B", "DC-BE-2", "DC-BE-1", "DC-BE-0",
				"BE-0", "BE-1", "BE-2", "C",
				"AE-2", "DC-C", "DC-BE-2",
				"AA-2", "DC-BA-2",
				"AE-1", "DC-BE-1",
				"AA-1", "DC-BA-1",
				"AE-0", "DC-BE-0",
			))
		})

		It("unwinds only the scopes that end: an inner Ordered container ending before its outer one", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("BE-0", DC("DC-BE-0")))
				AfterEach(rt.T("AE-0"))
				Context("outer", Ordered, func() {
					BeforeAll(rt.T("BA-1", DC("DC-BA-1")))
					AfterAll(rt.T("AA-1"))
					BeforeEach(rt.T("BE-1", DC("DC-BE-1")))
					AfterEach(rt.T("AE-1"))
					Context("inner", Ordered, func() {
						BeforeAll(rt.T("BA-2", DC("DC-BA-2")))
						AfterAll(rt.T("AA-2"))
						BeforeEach(rt.T("BE-2", DC("DC-BE-2")))
						AfterEach(rt.T("AE-2"))
						It("A", rt.T("A", DC("DC-A")))
					})
					It("B", rt.T("B", DC("DC-B")))
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"BE-0", "BA-1", "BE-1", "BA-2", "BE-2", "A",
				"AE-2", "DC-A", "DC-BE-2",
				"AA-2", "DC-BA-2",
				"AE-1", "AE-0", "DC-BE-1", "DC-BE-0",
				"BE-0", "BE-1", "B",
				"AE-1", "DC-B", "DC-BE-1",
				"AA-1", "DC-BA-1",
				"AE-0", "DC-BE-0",
			))
		})

		It("unwinds a BeforeEach declared before a OncePerOrdered BeforeEach at the same level, and its AfterEach, after the OncePerOrdered layer", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("BE", DC("DC-BE")))
				BeforeEach(rt.T("OPO-BE", DC("DC-OPO-BE")), OncePerOrdered)
				AfterEach(rt.T("AE"))
				AfterEach(rt.T("OPO-AE"), OncePerOrdered)
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					AfterAll(rt.T("AA"))
					It("A", rt.T("A"))
					It("B", rt.T("B", DC("DC-B")))
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"BE", "OPO-BE", "BA", "A", "AE", "DC-BE",
				"BE", "B", "DC-B", "AA", "DC-BA", "OPO-AE", "DC-OPO-BE", "AE", "DC-BE",
			))
		})

		It("unwinds a OncePerOrdered AfterEach with the last OncePerOrdered BeforeEach at its level", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("OPO1-BE", DC("DC-OPO1-BE")), OncePerOrdered)
				BeforeEach(rt.T("OPO2-BE", DC("DC-OPO2-BE")), OncePerOrdered)
				AfterEach(rt.T("OPO-AE"), OncePerOrdered)
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					AfterAll(rt.T("AA"))
					It("only", rt.T("only"))
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"OPO1-BE", "OPO2-BE", "BA", "only",
				"AA", "DC-BA", "OPO-AE", "DC-OPO2-BE", "DC-OPO1-BE",
			))
		})

		It("unwinds each AfterEach with the last BeforeEach of its kind when plain and OncePerOrdered BeforeEach nodes mix at one level", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("BE1", DC("DC-BE1")))
				BeforeEach(rt.T("OPO-BE", DC("DC-OPO-BE")), OncePerOrdered)
				BeforeEach(rt.T("BE2", DC("DC-BE2")))
				AfterEach(rt.T("AE"))
				AfterEach(rt.T("OPO-AE"), OncePerOrdered)
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					AfterAll(rt.T("AA"))
					It("A", rt.T("A"))
					It("B", rt.T("B", DC("DC-B")))
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"BE1", "OPO-BE", "BE2", "BA", "A", "AE", "DC-BE2", "DC-BE1",
				"BE1", "BE2", "B",
				"DC-B",
				"AA", "DC-BA",
				"AE", "DC-BE2",
				"OPO-AE", "DC-OPO-BE",
				"DC-BE1",
			))
		})

		It("unwinds each JustAfterEach with the last JustBeforeEach of its kind when plain and OncePerOrdered JustBeforeEach nodes mix at one level", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				JustBeforeEach(rt.T("JBE1", DC("DC-JBE1")))
				JustBeforeEach(rt.T("OPO-JBE", DC("DC-OPO-JBE")), OncePerOrdered)
				JustBeforeEach(rt.T("JBE2", DC("DC-JBE2")))
				JustAfterEach(rt.T("JAE"))
				JustAfterEach(rt.T("OPO-JAE"), OncePerOrdered)
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					AfterAll(rt.T("AA"))
					It("A", rt.T("A"))
					It("B", rt.T("B", DC("DC-B")))
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"BA", "JBE1", "OPO-JBE", "JBE2", "A", "JAE", "DC-JBE2", "DC-JBE1",
				"JBE1", "JBE2", "B",
				"JAE", "DC-B", "DC-JBE2",
				"OPO-JAE", "DC-OPO-JBE",
				"DC-JBE1",
				"AA", "DC-BA",
			))
		})

		It("places JustAfterEach nodes, OncePerOrdered ones included, with the last JustBeforeEach of their kind at their level, after every BeforeEach and BeforeAll", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("BE-O", DC("DC-BE-O")))
				AfterEach(rt.T("AE-O"))
				JustBeforeEach(rt.T("JBE-O", DC("DC-JBE-O")))
				JustBeforeEach(rt.T("OPO-JBE", DC("DC-OPO-JBE")), OncePerOrdered)
				JustAfterEach(rt.T("JAE-O"))
				JustAfterEach(rt.T("OPO-JAE"), OncePerOrdered)
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					AfterAll(rt.T("AA"))
					JustBeforeEach(rt.T("JBE-I", DC("DC-JBE-I")))
					JustAfterEach(rt.T("JAE-I"))
					It("A", rt.T("A"))
					It("B", rt.T("B", DC("DC-B")))
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"BE-O", "BA", "JBE-O", "OPO-JBE", "JBE-I", "A", "JAE-I", "JAE-O", "AE-O", "DC-JBE-I", "DC-JBE-O", "DC-BE-O",
				"BE-O", "JBE-O", "JBE-I", "B",
				"JAE-I", "DC-B", "DC-JBE-I",
				"OPO-JAE", "DC-OPO-JBE",
				"JAE-O", "DC-JBE-O",
				"AA", "DC-BA",
				"AE-O", "DC-BE-O",
			))
		})

		It("unwinds a OncePerOrdered JustBeforeEach set up on an earlier spec outside a BeforeAll that ran after it", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				JustBeforeEach(rt.T("OPO-JBE", DC("OPO-JBE-DC")), OncePerOrdered)
				JustAfterEach(rt.T("OPO-JAE"), OncePerOrdered)
				Context("O1", Ordered, func() {
					BeforeAll(rt.T("BA1", DC("BA1-DC")))
					AfterAll(rt.T("AA1"))
					It("a", rt.T("a"))
					Context("O2", Ordered, func() {
						BeforeAll(rt.T("BA2", DC("BA2-DC")))
						AfterAll(rt.T("AA2"))
						It("b", rt.T("b", DC("b-DC")))
					})
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"BA1", "OPO-JBE", "a",
				"BA2", "b", "b-DC",
				"AA2", "BA2-DC",
				"OPO-JAE", "OPO-JBE-DC",
				"AA1", "BA1-DC",
			))
		})

		It("unwinds a BeforeEach of a nested container whose specs all run after a OncePerOrdered JustBeforeEach inside that JustBeforeEach's layer", func() {
			server := false
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				JustBeforeEach(func() {
					rt.Run("OPO-JBE")
					server = true
					DeferCleanup(func() {
						rt.Run("OPO-JBE-DC")
						server = false
					})
				}, OncePerOrdered)
				Context("O1", Ordered, func() {
					It("a", rt.T("a"))
					Context("O2", func() {
						BeforeEach(func() {
							rt.Run("BE2")
							DeferCleanup(func() {
								rt.Run(fmt.Sprintf("BE2-DC: server up %t", server))
								if !server {
									F("the server is down")
								}
							})
						})
						It("b", rt.T("b"))
					})
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked("OPO-JBE", "a", "BE2", "b", "BE2-DC: server up true", "OPO-JBE-DC"))
		})

		It("unwinds everything a later nested container sets up, and the outer JustBeforeEach nodes that run after the OncePerOrdered JustBeforeEach on that spec, inside its layer", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				JustBeforeEach(rt.T("JBE-O", DC("DC-JBE-O")))
				JustBeforeEach(rt.T("OPO-JBE", DC("DC-OPO-JBE")), OncePerOrdered)
				JustAfterEach(rt.T("OPO-JAE"), OncePerOrdered)
				Context("O1", Ordered, func() {
					It("a", rt.T("a"))
					Context("O2", func() {
						BeforeEach(rt.T("BE2", DC("DC-BE2")))
						AfterEach(rt.T("AE2"))
						It("b", rt.T("b", DC("DC-b")))
					})
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"JBE-O", "OPO-JBE", "a", "DC-JBE-O",
				"BE2", "JBE-O", "b",
				"AE2", "DC-b", "DC-JBE-O", "DC-BE2",
				"OPO-JAE", "DC-OPO-JBE",
			))
		})

		It("unwinds the OncePerOrdered JustBeforeEach layer with the BeforeEach layers when it is the only scope that ends", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("BE-O", DC("DC-BE-O")))
				AfterEach(rt.T("AE-O"))
				JustBeforeEach(rt.T("OPO-JBE", DC("DC-OPO-JBE")), OncePerOrdered)
				JustAfterEach(rt.T("OPO-JAE"), OncePerOrdered)
				JustAfterEach(rt.T("JAE-O"))
				Context("ordered", Ordered, func() {
					It("A", rt.T("A", DC("DC-A")))
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"BE-O", "OPO-JBE", "A", "JAE-O", "DC-A", "OPO-JAE", "DC-OPO-JBE", "AE-O", "DC-BE-O",
			))
		})
	})

	Describe("when the last spec does not pass", func() {
		// an outer BeforeEach and AfterEach around an Ordered container with a BeforeAll, an AfterAll and an inner AfterEach
		suite := func(it func(), aa func(), ae func(), be func()) func() {
			return func() {
				BeforeEach(func() {
					rt.Run("BE")
					DeferCleanup(rt.T("DC-BE"))
					if CurrentSpecReport().LeafNodeText == "B" {
						be()
					}
				})
				AfterEach(func() {
					rt.Run("AE")
					if CurrentSpecReport().LeafNodeText == "B" {
						ae()
					}
				})
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					AfterAll(rt.T("AA", aa))
					AfterEach(rt.T("IAE"))
					It("A", rt.T("A"))
					It("B", func() {
						rt.Run("B")
						DeferCleanup(rt.T("DC-B"))
						it()
					})
				})
			}
		}
		nothing := func() {}
		failWith := func(message string) func() { return func() { F(message) } }

		It("unwinds layer by layer after a failing It, and reports the It's failure", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, suite(failWith("it-fail"), nothing, nothing, nothing))
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked(
				"BE", "BA", "A", "IAE", "AE", "DC-BE",
				"BE", "B", "IAE", "DC-B", "AA", "DC-BA", "AE", "DC-BE",
			))
			Ω(reporter.Did.Find("B")).Should(HaveFailed("it-fail", FailureNodeType(types.NodeTypeIt)))
			Ω(reporter.Did.Find("B").AdditionalFailures).Should(BeEmpty())
		})

		It("runs a failing outer AfterEach after the AfterAll, and reports its failure", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, suite(nothing, nothing, failWith("ae-fail"), nothing))
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked(
				"BE", "BA", "A", "IAE", "AE", "DC-BE",
				"BE", "B", "IAE", "DC-B", "AA", "DC-BA", "AE", "DC-BE",
			))
			Ω(reporter.Did.Find("B")).Should(HaveFailed("ae-fail", FailureNodeType(types.NodeTypeAfterEach)))
			Ω(reporter.Did.Find("B").AdditionalFailures).Should(BeEmpty())
		})

		It("runs the rest of the teardown after a failing AfterAll, and reports its failure", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, suite(nothing, failWith("aa-fail"), nothing, nothing))
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked(
				"BE", "BA", "A", "IAE", "AE", "DC-BE",
				"BE", "B", "IAE", "DC-B", "AA", "DC-BA", "AE", "DC-BE",
			))
			Ω(reporter.Did.Find("B")).Should(HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll)))
			Ω(reporter.Did.Find("B").AdditionalFailures).Should(BeEmpty())
		})

		It("reports the AfterAll's failure, the first in the new order, when the AfterAll and an outer AfterEach both fail", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, suite(nothing, failWith("aa-fail"), failWith("ae-fail"), nothing))
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked(
				"BE", "BA", "A", "IAE", "AE", "DC-BE",
				"BE", "B", "IAE", "DC-B", "AA", "DC-BA", "AE", "DC-BE",
			))
			Ω(reporter.Did.Find("B")).Should(HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll)))
			Ω(reporter.Did.Find("B").AdditionalFailures).Should(HaveExactElements(HaveField("Failure.Message", "ae-fail")))
		})

		It("runs the AfterAll before the outer AfterEach when an outer BeforeEach fails on the last spec", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, suite(nothing, nothing, nothing, failWith("be-fail")))
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked(
				"BE", "BA", "A", "IAE", "AE", "DC-BE",
				"BE", "AA", "DC-BA", "AE", "DC-BE",
			))
			Ω(reporter.Did.Find("B")).Should(HaveFailed("be-fail", FailureNodeType(types.NodeTypeBeforeEach)))
			Ω(reporter.Did.Find("B").AdditionalFailures).Should(BeEmpty())
		})

		It("fires every DeferOnFailure, whatever its layer, when a teardown node fails after the inner layers have unwound", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(func() {
					rt.Run("BE")
					DeferCleanup(rt.T("DC-BE"))
					DeferOnFailure(rt.T("OF-BE"))
				})
				AfterEach(func() {
					rt.Run("AE")
					if CurrentSpecReport().LeafNodeText == "B" {
						F("ae-fail")
					}
				})
				Context("ordered", Ordered, func() {
					BeforeAll(func() {
						rt.Run("BA")
						DeferCleanup(rt.T("DC-BA"))
						DeferOnFailure(rt.T("OF-BA"))
					})
					AfterAll(rt.T("AA"))
					It("A", rt.T("A"))
					It("B", func() {
						rt.Run("B")
						DeferCleanup(rt.T("DC-B"))
						DeferOnFailure(rt.T("OF-B"))
					})
				})
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked(
				"BE", "BA", "A", "AE", "DC-BE",
				"BE", "B", "DC-B", "AA", "DC-BA", "AE", "OF-B", "OF-BE", "OF-BA", "DC-BE",
			))
			Ω(reporter.Did.Find("B")).Should(HaveFailed("ae-fail", FailureNodeType(types.NodeTypeAfterEach)))
		})

		It("keeps the usual order for the teardown that ran before a middle spec's outer AfterEach fails, and unwinds the scopes the failure ends from there", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("OPO-BE", DC("OPO-BE-DC")), OncePerOrdered)
				AfterEach(rt.T("OPO-AE"), OncePerOrdered)
				BeforeEach(rt.T("BE", DC("BE-DC")))
				AfterEach(func() {
					rt.Run("AE")
					if CurrentSpecReport().LeafNodeText == "middle" {
						F("ae-fail")
					}
				})
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("BA-DC")))
					AfterAll(rt.T("AA"))
					AfterEach(rt.T("IAE"))
					It("first", rt.T("first", DC("IT-DC")))
					It("middle", rt.T("middle", DC("IT-DC")))
					It("last", rt.T("last", DC("IT-DC")))
				})
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked(
				"OPO-BE", "BE", "BA", "first", "IAE", "AE", "IT-DC", "BE-DC",
				"BE", "middle", "IAE", "AE", "IT-DC", "AA", "BA-DC", "BE-DC", "OPO-AE", "OPO-BE-DC",
			))
			Ω(reporter.Did.Find("middle")).Should(HaveFailed("ae-fail", FailureNodeType(types.NodeTypeAfterEach)))
			Ω(reporter.Did.Find("last")).Should(HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE))
		})

		It("unwinds layer by layer when the last It skips", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, suite(func() { Skip("skip") }, nothing, nothing, nothing))
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"BE", "BA", "A", "IAE", "AE", "DC-BE",
				"BE", "B", "IAE", "DC-B", "AA", "DC-BA", "AE", "DC-BE",
			))
			Ω(reporter.Did.Find("B")).Should(HaveBeenSkippedWithMessage("skip"))
		})

		It("carries on unwinding layer by layer when the last spec's teardown is interrupted", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("BE", DC("DC-BE")))
				AfterEach(rt.T("AE"))
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					AfterAll(rt.T("AA"))
					AfterEach(rt.T("IAE"))
					It("A", rt.T("A"))
					It("B", func() {
						rt.Run("B")
						DeferCleanup(func() {
							rt.Run("DC-B")
							interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
							time.Sleep(time.Minute)
						})
					})
				})
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked(
				"BE", "BA", "A", "IAE", "AE", "DC-BE",
				"BE", "B", "IAE", "DC-B", "AA", "DC-BA", "AE", "DC-BE",
			))
			Ω(reporter.Did.Find("B")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
		})

		It("unwinds the inner layer up to the BeforeEach that failed inside the container", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("BE", DC("DC-BE")))
				AfterEach(rt.T("AE"))
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					AfterAll(rt.T("AA"))
					BeforeEach(func() {
						rt.Run("IBE")
						DeferCleanup(rt.T("DC-IBE"))
						if CurrentSpecReport().LeafNodeText == "B" {
							F("ibe-fail")
						}
					})
					AfterEach(rt.T("IAE"))
					It("A", rt.T("A"))
					It("B", rt.T("B"))
				})
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked(
				"BE", "BA", "IBE", "A", "IAE", "AE", "DC-IBE", "DC-BE",
				"BE", "IBE", "IAE", "DC-IBE", "AA", "DC-BA", "AE", "DC-BE",
			))
			Ω(reporter.Did.Find("B")).Should(HaveFailed("ibe-fail", FailureNodeType(types.NodeTypeBeforeEach)))
		})
	})

	Describe("when a skipped spec carries the teardown", func() {
		It("unwinds the open scopes in the order they were set up, OncePerOrdered layers included", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("BE", DC("BE-DC")))
				BeforeEach(rt.T("OPO-BE", DC("OPO-BE-DC")), OncePerOrdered)
				AfterEach(rt.T("OPO-AE"), OncePerOrdered)
				JustBeforeEach(rt.T("OPO-JBE", DC("OPO-JBE-DC")), OncePerOrdered)
				JustAfterEach(rt.T("OPO-JAE"), OncePerOrdered)
				AfterEach(rt.T("AE"))
				Context("O1", Ordered, func() {
					BeforeAll(rt.T("BA1", DC("BA1-DC")))
					AfterAll(rt.T("AA1"))
					It("a", rt.T("a"))
					Context("O2", Ordered, func() {
						BeforeAll(rt.T("BA2", DC("BA2-DC")))
						AfterAll(rt.T("AA2"))
						It("b", rt.T("b"))
						It("c", rt.T("c"))
					})
					It("d", rt.T("d"))
				})
				ReportAfterEach(func(ctx SpecContext, report types.SpecReport) {
					rt.Run("RAE-" + report.LeafNodeText)
					if report.LeafNodeText == "b" {
						interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
						<-ctx.Done()
					}
				})
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked(
				"BE", "OPO-BE", "BA1", "OPO-JBE", "a", "AE", "BE-DC", "RAE-a",
				"BE", "BA2", "b", "AE", "BE-DC", "RAE-b",
				"AA2", "BA2-DC",
				"OPO-JAE", "OPO-JBE-DC",
				"AA1", "BA1-DC",
				"OPO-AE", "OPO-BE-DC",
				"RAE-c", "RAE-d",
			))
			Ω(reporter.Did.Find("c")).Should(HaveBeenSkipped())
			Ω(reporter.Did.Find("d")).Should(HaveBeenSkipped())
		})
	})

	Describe("when the last spec is attempted more than once", func() {
		It("tears down a failing flaky attempt as usual, and the passing one layer by layer", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("BE", DC("DC-BE")))
				AfterEach(rt.T("AE"))
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					AfterAll(rt.T("AA"))
					AfterEach(rt.T("IAE"))
					It("A", rt.T("A"))
					It("B", FlakeAttempts(2), func() {
						attempt := CurrentSpecReport().NumAttempts
						rt.Run(fmt.Sprintf("B#%d", attempt))
						DeferCleanup(rt.T(fmt.Sprintf("DC-B#%d", attempt)))
						if attempt == 1 {
							F("fail")
						}
					})
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"BE", "BA", "A", "IAE", "AE", "DC-BE",
				"BE", "B#1", "IAE", "AE", "DC-B#1", "DC-BE",
				"BE", "B#2", "IAE", "DC-B#2", "AA", "DC-BA", "AE", "DC-BE",
			))
			Ω(reporter.Did.Find("B")).Should(HavePassed(NumAttempts(2)))
		})

		// these pin today's behaviour: when the spec passes and a teardown node then fails on a flaky attempt, the attempt is
		// retried even though some of the container's teardown has already run on it
		flakyLastSpec := func(aeFails bool, aaFails bool) func() {
			failOnFirstAttempt := func(fails bool, message string) func() {
				return func() {
					if fails && CurrentSpecReport().LeafNodeText == "B" && CurrentSpecReport().NumAttempts == 1 {
						F(message)
					}
				}
			}
			return func() {
				BeforeEach(rt.T("BE", DC("DC-BE")))
				AfterEach(rt.T("AE", failOnFirstAttempt(aeFails, "ae-fail")))
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					AfterAll(rt.T("AA", failOnFirstAttempt(aaFails, "aa-fail")))
					It("A", rt.T("A"))
					It("B", FlakeAttempts(2), func() {
						attempt := CurrentSpecReport().NumAttempts
						rt.Run(fmt.Sprintf("B#%d", attempt))
						DeferCleanup(rt.T(fmt.Sprintf("DC-B#%d", attempt)))
					})
				})
			}
		}

		It("retries a passing flaky last spec whose outer AfterEach fails, after its container's teardown has run", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, flakyLastSpec(true, false))
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"BE", "BA", "A", "AE", "DC-BE",
				"BE", "B#1", "DC-B#1", "AA", "DC-BA", "AE", "DC-BE",
				"BE", "B#2", "DC-B#2", "AA", "AE", "DC-BE",
			))
			Ω(reporter.Did.Find("B")).Should(HavePassed(NumAttempts(2)))
			Ω(reporter.Did.Find("B").AdditionalFailures).Should(HaveExactElements(HaveField("Failure.Message", ContainSubstring("ae-fail"))))
		})

		It("retries a passing flaky last spec whose AfterAll fails, holding the BeforeAll's DeferCleanup for the retry", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, flakyLastSpec(false, true))
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"BE", "BA", "A", "AE", "DC-BE",
				"BE", "B#1", "DC-B#1", "AA", "AE", "DC-BE",
				"BE", "B#2", "DC-B#2", "AA", "DC-BA", "AE", "DC-BE",
			))
			Ω(reporter.Did.Find("B")).Should(HavePassed(NumAttempts(2)))
			Ω(reporter.Did.Find("B").AdditionalFailures).Should(HaveExactElements(HaveField("Failure.Message", ContainSubstring("aa-fail"))))
		})

		It("tears down a repeating attempt as usual, and the final one layer by layer", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("BE", DC("DC-BE")))
				AfterEach(rt.T("AE"))
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					AfterAll(rt.T("AA"))
					AfterEach(rt.T("IAE"))
					It("A", rt.T("A"))
					It("B", MustPassRepeatedly(2), func() {
						attempt := CurrentSpecReport().NumAttempts
						rt.Run(fmt.Sprintf("B#%d", attempt))
						DeferCleanup(rt.T(fmt.Sprintf("DC-B#%d", attempt)))
					})
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"BE", "BA", "A", "IAE", "AE", "DC-BE",
				"BE", "B#1", "IAE", "AE", "DC-B#1", "DC-BE",
				"BE", "B#2", "IAE", "DC-B#2", "AA", "DC-BA", "AE", "DC-BE",
			))
			Ω(reporter.Did.Find("B")).Should(HavePassed(NumAttempts(2)))
		})

		It("on a repeating attempt that fails in its teardown, unwinds the scopes the failure ends layer by layer", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("BE", DC("DC-BE")))
				AfterEach(rt.T("AE"))
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					AfterAll(rt.T("AA"))
					AfterEach(rt.T("IAE", func() {
						if CurrentSpecReport().NumAttempts == 1 && CurrentSpecReport().LeafNodeText == "B" {
							F("iae-fail")
						}
					}))
					It("A", rt.T("A"))
					It("B", MustPassRepeatedly(3), func() {
						attempt := CurrentSpecReport().NumAttempts
						rt.Run(fmt.Sprintf("B#%d", attempt))
						DeferCleanup(rt.T(fmt.Sprintf("DC-B#%d", attempt)))
					})
				})
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked(
				"BE", "BA", "A", "IAE", "AE", "DC-BE",
				"BE", "B#1", "IAE", "DC-B#1", "AA", "DC-BA", "AE", "DC-BE",
			))
			Ω(reporter.Did.Find("B")).Should(HaveFailed("iae-fail", NumAttempts(1)))
		})
	})

	Describe("when a repeating attempt's outer AfterEach fails", func() {
		It("keeps the usual order for the teardown that ran first, then unwinds the scopes the failure ends", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("OPO-BE", DC("OPO-BE-DC")), OncePerOrdered)
				AfterEach(rt.T("OPO-AE"), OncePerOrdered)
				BeforeEach(rt.T("BE", DC("BE-DC")))
				AfterEach(func() {
					rt.Run("AE")
					if CurrentSpecReport().LeafNodeText == "last" && CurrentSpecReport().NumAttempts == 1 {
						F("ae-fail")
					}
				})
				Context("ordered", Ordered, func() {
					BeforeAll(rt.T("BA", DC("BA-DC")))
					AfterAll(rt.T("AA", DC("AA-DC")))
					AfterEach(rt.T("IAE"))
					It("first", rt.T("first", DC("IT-DC")))
					It("last", MustPassRepeatedly(2), rt.T("last", DC("IT-DC")))
				})
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked(
				"OPO-BE", "BE", "BA", "first", "IAE", "AE", "IT-DC", "BE-DC",
				"BE", "last", "IAE", "AE", "IT-DC", "AA", "AA-DC", "BA-DC", "BE-DC", "OPO-AE", "OPO-BE-DC",
			))
			Ω(reporter.Did.Find("last")).Should(HaveFailed("ae-fail", NumAttempts(1)))
		})
	})

	Describe("suites without run-once scopes", func() {
		It("keeps Ginkgo's usual teardown order: every after node innermost first, then every DeferCleanup newest first", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("BE-0", DC("DC-BE-0")))
				JustBeforeEach(rt.T("JBE-0", DC("DC-JBE-0")))
				AfterEach(rt.T("AE-0", DC("DC-AE-0")))
				JustAfterEach(rt.T("JAE-0"))
				Context("container", func() {
					BeforeEach(rt.T("BE-1", DC("DC-BE-1")))
					JustBeforeEach(rt.T("JBE-1", DC("DC-JBE-1")))
					AfterEach(rt.T("AE-1"))
					JustAfterEach(rt.T("JAE-1", DC("DC-JAE-1")))
					It("A", rt.T("A", DC("DC-A")))
				})
				Context("ordered without run-once nodes", Ordered, func() {
					BeforeEach(rt.T("BE-2", DC("DC-BE-2")))
					AfterEach(rt.T("AE-2"))
					It("B", rt.T("B", DC("DC-B")))
				})
			})
			Ω(success).Should(BeTrue())
			Ω(rt).Should(HaveTracked(
				"BE-0", "BE-1", "JBE-0", "JBE-1", "A", "JAE-1", "JAE-0", "AE-1", "AE-0",
				"DC-AE-0", "DC-JAE-1", "DC-A", "DC-JBE-1", "DC-JBE-0", "DC-BE-1", "DC-BE-0",
				"BE-0", "BE-2", "JBE-0", "B", "JAE-0", "AE-2", "AE-0",
				"DC-AE-0", "DC-B", "DC-JBE-0", "DC-BE-2", "DC-BE-0",
			))
		})
	})
})
