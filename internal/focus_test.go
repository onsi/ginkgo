package internal_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/internal"
	"github.com/onsi/ginkgo/v2/internal/focusfailures"
	"github.com/onsi/ginkgo/v2/types"
)

var _ = Describe("Focus", func() {
	Describe("ApplyNestedFocusToTree", func() {
		It("unfocuses parent nodes that have a focused child node somewhere in their tree", func() {
			tree := TN(N(ntCon, "root", Focus), //should lose focus
				TN(N(ntCon, "A", Focus), //should stay focused
					TN(N(ntIt)),
					TN(N(ntIt)),
				),
				TN(N(ntCon),
					TN(N(ntIt)),
					TN(N(ntIt, "B", Focus)), //should stay focused
				),
				TN(N(ntCon, "C", Focus), //should lose focus
					TN(N(ntIt)),
					TN(N(ntIt, "D", Focus)), //should stay focused
				),
				TN(N(ntCon, "E", Focus), //should lose focus
					TN(N(ntIt)),
					TN(N(ntCon),
						TN(N(ntIt)),
						TN(N(ntIt, "F", Focus)), // should stay focused
					),
				),
				TN(N(ntCon, "G", Focus), //should lose focus
					TN(N(ntIt)),
					TN(N(ntCon, "H", Focus), //should lose focus
						TN(N(ntIt)),
						TN(N(ntIt, "I", Focus)), //should stay focused
					),
					TN(N(ntCon, "J", Focus), // should stay focused
						TN(N(ntIt)),
					),
				),
			)

			internal.ApplyNestedFocusPolicyToTree(tree)
			Ω(mustFindNodeWithText(tree, "root").MarkedFocus).Should(BeFalse())
			Ω(mustFindNodeWithText(tree, "A").MarkedFocus).Should(BeTrue())
			Ω(mustFindNodeWithText(tree, "B").MarkedFocus).Should(BeTrue())
			Ω(mustFindNodeWithText(tree, "C").MarkedFocus).Should(BeFalse())
			Ω(mustFindNodeWithText(tree, "D").MarkedFocus).Should(BeTrue())
			Ω(mustFindNodeWithText(tree, "E").MarkedFocus).Should(BeFalse())
			Ω(mustFindNodeWithText(tree, "F").MarkedFocus).Should(BeTrue())
			Ω(mustFindNodeWithText(tree, "G").MarkedFocus).Should(BeFalse())
			Ω(mustFindNodeWithText(tree, "H").MarkedFocus).Should(BeFalse())
			Ω(mustFindNodeWithText(tree, "I").MarkedFocus).Should(BeTrue())
			Ω(mustFindNodeWithText(tree, "J").MarkedFocus).Should(BeTrue())
		})

		It("does not unfocus parent nodes if a focused child is the child of a pending child", func() {
			tree := TN(N(ntCon),
				TN(N(ntCon, "A", Focus), //should stay focused
					TN(N(ntIt)),
					TN(N(ntCon, "B", Pending), //should stay pending
						TN(N(ntIt)),
						TN(N(ntIt, "C", Focus)), //should stay focused
					),
				),
			)

			internal.ApplyNestedFocusPolicyToTree(tree)
			Ω(mustFindNodeWithText(tree, "A").MarkedFocus).Should(BeTrue())
			Ω(mustFindNodeWithText(tree, "B").MarkedPending).Should(BeTrue())
			Ω(mustFindNodeWithText(tree, "C").MarkedFocus).Should(BeTrue())
		})
	})

	Describe("ApplyFocusToSpecs", func() {
		var specs Specs
		var description string
		var suiteLabels Labels
		var suiteSemVerConstraints SemVerConstraints
		var suiteComponentSemVerConstraints ComponentSemVerConstraints
		var conf types.SuiteConfig

		harvestSkips := func(specs Specs) []bool {
			out := []bool{}
			for _, spec := range specs {
				out = append(out, spec.Skip)
			}
			return out
		}

		BeforeEach(func() {
			description = "Silmarillion Suite"
			suiteLabels = Labels{"SuiteLabel", "TopLevelLabel"}
			conf = types.SuiteConfig{}
		})

		Context("when there are specs with nodes marked pending", func() {
			BeforeEach(func() {
				specs = Specs{
					S(N(), N()),
					S(N(), N()),
					S(N(), N(Pending)),
					S(N(), N()),
					S(N(Pending)),
				}
			})

			It("skips those specs", func() {
				specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
				Ω(harvestSkips(specs)).Should(Equal([]bool{false, false, true, false, true}))
				Ω(hasProgrammaticFocus).Should(BeFalse())
			})
		})

		Context("when there are specs with nodes marked focused", func() {
			BeforeEach(func() {
				specs = Specs{
					S(N(), N()),
					S(N(), N()),
					S(N(), N(Focus)),
					S(N()),
					S(N(Focus)),
				}
			})
			It("skips any other specs and notes that it has programmatic focus", func() {
				specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
				Ω(harvestSkips(specs)).Should(Equal([]bool{true, true, false, true, false}))
				Ω(hasProgrammaticFocus).Should(BeTrue())
			})

			Context("when the specs with nodes marked focused also have nodes marked pending ", func() {
				BeforeEach(func() {
					specs = Specs{
						S(N(), N()),
						S(N(), N()),
						S(N(Pending), N(Focus)),
						S(N()),
					}
				})
				It("does not skip any other specs and notes that it does not have programmatic focus", func() {
					specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
					Ω(harvestSkips(specs)).Should(Equal([]bool{false, false, true, false}))
					Ω(hasProgrammaticFocus).Should(BeFalse())
				})
			})
		})

		Context("when there are focus strings and/or skip strings configured", func() {
			BeforeEach(func() {
				specs = Specs{
					S(N("blue"), N("dragon")),
					S(N("blue"), N("Dragon")),
					S(N("red dragon"), N()),
					S(N("green dragon"), N()),
					S(N(Pending), N("blue Dragon")),
					S(N("yellow dragon")),
					S(N("yellow dragon")),
				}
			})

			Context("when there are focus strings configured", func() {
				BeforeEach(func() {
					conf.FocusStrings = []string{"blue [dD]ra", "(red|green) dragon"}
				})

				It("overrides any programmatic focus, runs only specs that match the focus string, and continues to skip specs with nodes marked pending", func() {
					specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
					Ω(harvestSkips(specs)).Should(Equal([]bool{false, false, false, false, true, true, true}))
					Ω(hasProgrammaticFocus).Should(BeFalse())
				})

				It("includes the description string in the search", func() {
					conf.FocusStrings = []string{"Silmaril"}
					specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
					Ω(harvestSkips(specs)).Should(Equal([]bool{false, false, false, false, true, false, false}))
					Ω(hasProgrammaticFocus).Should(BeFalse())
				})
			})

			DescribeTable("ignores empty focus and skip strings", func(focus []string, skip []string, expected []bool) {
				conf.FocusStrings = focus
				conf.SkipStrings = skip
				specs, _ := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
				Ω(harvestSkips(specs)).Should(Equal(expected))
			},
				Entry("an empty focus string after another", []string{"red", ""}, nil, []bool{true, true, false, true, true, true, true}),
				Entry("an empty focus string before another", []string{"", "red"}, nil, []bool{true, true, false, true, true, true, true}),
				Entry("an empty skip string after another", nil, []string{"red", ""}, []bool{false, false, true, false, true, false, false}),
				Entry("an empty skip string before another", nil, []string{"", "red"}, []bool{false, false, true, false, true, false, false}),
				Entry("only empty strings", []string{"", ""}, []string{"", ""}, []bool{false, false, false, false, true, false, false}),
			)

			Context("when there are skip strings configured", func() {
				BeforeEach(func() {
					conf.SkipStrings = []string{"blue [dD]ragon", "red dragon"}
				})

				It("overrides any programmatic focus, and runs specs that don't match the skip strings, and continues to skip specs with nodes marked pending", func() {
					specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
					Ω(harvestSkips(specs)).Should(Equal([]bool{true, true, true, false, true, false, false}))
					Ω(hasProgrammaticFocus).Should(BeFalse())
				})

				It("includes the description string in the search", func() {
					conf.SkipStrings = []string{"Silmaril"}
					specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
					Ω(harvestSkips(specs)).Should(Equal([]bool{true, true, true, true, true, true, true}))
					Ω(hasProgrammaticFocus).Should(BeFalse())
				})
			})

			Context("when skip and focus are configured", func() {
				BeforeEach(func() {
					conf.FocusStrings = []string{"blue [dD]ragon", "(red|green) dragon"}
					conf.SkipStrings = []string{"red dragon", "Dragon"}
				})

				It("ORs both together", func() {
					specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
					Ω(harvestSkips(specs)).Should(Equal([]bool{false, true, true, false, true, true, true}))
					Ω(hasProgrammaticFocus).Should(BeFalse())
				})
			})
		})

		Context("when configured to focus/skip files", func() {
			BeforeEach(func() {
				specs = Specs{
					S(N(CL("file_a", 1))),               //include because "file_:1" is in FocusFiles
					S(N(CL("file_b", 3, "file_b", 15))), //include because "file_:15-21" is in FocusFiles
					S(N(CL("file_b", 17))),              //skip because "_b:17" is in SkipFiles
					S(N(CL("file_b", 20), Pending)),     //skip because spec is flagged pending
					S(N(CL("c", 3))),                    //skip because "c" is not in FocusFiles
					S(N(CL("d", 17))),                   //include because "d " is in FocusFiles
				}

				conf.FocusFiles = []string{"file_:1,15-21", "d"}
				conf.SkipFiles = []string{"_b:17"}
			})

			It("applies a file-based focus and skip filter", func() {
				specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
				Ω(harvestSkips(specs)).Should(Equal([]bool{false, false, true, true, true, false}))
				Ω(hasProgrammaticFocus).Should(BeFalse())
			})
		})

		Context("when configured with a single-line file filter", func() {
			BeforeEach(func() {
				// file_a                         file_b
				//  5 Describe("outer")            8 It("other")
				//  6   BeforeEach (to line 8)
				// 11   It("first") (to line 13)
				// 16   Context("inner")
				// 17     BeforeEach (to line 19)
				// 21     It("second") (to line 23)
				// 26   It("third") (to line 28)
				outer := func() []Node {
					return []Node{N(ntCon, "outer", CL("file_a", 5)), N(ntBef, CL("file_a", 6))}
				}
				inner := func() []Node {
					return []Node{N(ntCon, "inner", CL("file_a", 16)), N(ntBef, CL("file_a", 17))}
				}
				specs = Specs{
					S(append(outer(), N(ntIt, "first", CL("file_a", 11)))...),
					S(append(append(outer(), inner()...), N(ntIt, "second", CL("file_a", 21)))...),
					S(append(outer(), N(ntIt, "third", CL("file_a", 26)))...),
					S(N(ntIt, "other", CL("file_b", 8))),
				}
			})

			DescribeTable("--focus-file",
				func(filter string, expectedSkips ...bool) {
					conf.FocusFiles = []string{filter}
					specs, _ := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
					Ω(harvestSkips(specs)).Should(Equal(expectedSkips))
				},
				func(filter string, expectedSkips ...bool) string { return filter },
				Entry("a line in an It's body selects that It", "file_a:12", false, true, true, true),
				Entry("the last line of an It's body selects that It", "file_a:13", false, true, true, true),
				Entry("a line in a nested It's body selects that It", "file_a:22", true, false, true, true),
				Entry("an It's own line selects that It", "file_a:11", false, true, true, true),
				Entry("a container's own line selects all of its specs", "file_a:5", false, false, false, true),
				Entry("a line in a container's setup area selects the container's specs", "file_a:10", false, false, false, true),
				Entry("a line in a nested container's setup area selects the nested container's specs", "file_a:20", true, false, true, true),
				Entry("a line inside a BeforeEach body selects the specs the BeforeEach applies to", "file_a:7", false, false, false, true),
				Entry("a line inside a nested BeforeEach body selects the specs the nested BeforeEach applies to", "file_a:18", true, false, true, true),
				Entry("a line after the last It selects that It", "file_a:99", true, true, false, true),
				Entry("a line above every node selects nothing", "file_a:3", true, true, true, true),
				Entry("a line in a file with no matching nodes selects nothing", "file_c:12", true, true, true, true),
				Entry("a range is matched against declaration lines only", "file_a:12-14", true, true, true, true),
				Entry("a range matches a declaration line within it", "file_a:11-12", false, true, true, true),
				Entry("a comma list resolves each single line and keeps each range", "file_a:12,16-17", false, false, true, true),
				Entry("a comma list of single lines resolves each of them", "file_a:12,27", false, true, false, true),
				Entry("a comma list of single lines and ranges resolves each on its own", "file_a:22,26-27", true, false, false, true),
			)

			Context("with a BeforeEach declared below an It", func() {
				BeforeEach(func() {
					// file_c
					//  3 Describe("A")
					//  8   It("a1")
					// 12   BeforeEach (to line 14)
					// 16   It("a2")
					specs = Specs{
						S(N(ntCon, "A", CL("file_c", 3)), N(ntBef, CL("file_c", 12)), N(ntIt, "a1", CL("file_c", 8))),
						S(N(ntCon, "A", CL("file_c", 3)), N(ntBef, CL("file_c", 12)), N(ntIt, "a2", CL("file_c", 16))),
						S(N(ntIt, "other", CL("file_d", 8))),
					}
				})

				DescribeTable("--focus-file",
					func(filter string, expectedSkips ...bool) {
						conf.FocusFiles = []string{filter}
						specs, _ := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
						Ω(harvestSkips(specs)).Should(Equal(expectedSkips))
					},
					func(filter string, expectedSkips ...bool) string { return filter },
					Entry("the BeforeEach's own line selects all of the container's specs", "file_c:12", false, false, true),
					Entry("a line in the BeforeEach's body selects all of the container's specs", "file_c:13", false, false, true),
					Entry("a line in an It above the BeforeEach selects that It", "file_c:9", false, true, true),
				)

				It("resolves --skip-file the same way", func() {
					conf.SkipFiles = []string{"file_c:13"}
					specs, _ := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
					Ω(harvestSkips(specs)).Should(Equal([]bool{true, true, false}))
				})
			})

			Context("with a top-level setup node in a file with no containers", func() {
				BeforeEach(func() {
					// file_t
					//  4 var _ = BeforeEach (to line 6)
					specs = Specs{
						S(N(ntBef, CL("file_t", 4)), N(ntCon, "A", CL("file_a", 5)), N(ntIt, "first", CL("file_a", 11))),
						S(N(ntBef, CL("file_t", 4)), N(ntIt, "other", CL("file_b", 8))),
					}
				})

				DescribeTable("--focus-file",
					func(filter string, expectedSkips ...bool) {
						conf.FocusFiles = []string{filter}
						specs, _ := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
						Ω(harvestSkips(specs)).Should(Equal(expectedSkips))
					},
					func(filter string, expectedSkips ...bool) string { return filter },
					Entry("the setup node's own line selects every spec it applies to", "file_t:4", false, false),
					Entry("a line in the setup node's body selects every spec it applies to", "file_t:5", false, false),
					Entry("a line above the setup node selects nothing", "file_t:2", true, true),
				)

				It("resolves --skip-file the same way", func() {
					conf.SkipFiles = []string{"file_t:5"}
					specs, _ := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
					Ω(harvestSkips(specs)).Should(Equal([]bool{true, true}))
				})
			})

			It("resolves the line separately in each file the filename matches", func() {
				specs = Specs{
					S(N(ntCon, "one", CL("pkg/one_test.go", 3)), N(ntIt, "A", CL("pkg/one_test.go", 10))),
					S(N(ntCon, "one", CL("pkg/one_test.go", 3)), N(ntIt, "B", CL("pkg/one_test.go", 20))),
					S(N(ntCon, "two", CL("pkg/two_test.go", 3)), N(ntIt, "C", CL("pkg/two_test.go", 5))),
					S(N(ntCon, "two", CL("pkg/two_test.go", 3)), N(ntIt, "D", CL("pkg/two_test.go", 20))),
					S(N(ntCon, "three", CL("other/three_test.go", 3)), N(ntIt, "E", CL("other/three_test.go", 6))),
				}
				conf.FocusFiles = []string{"pkg/.*_test.go:12"}
				specs, _ := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
				Ω(harvestSkips(specs)).Should(Equal([]bool{false, true, false, true, true}))
			})

			It("does not select other files whose names the resolved filename would match as a pattern", func() {
				specs = Specs{
					S(N(ntIt, "A", CL("pkg/a.test.go", 4))),
					S(N(ntIt, "B", CL("pkg/axtest.go", 4))),
				}
				conf.FocusFiles = []string{`a\.test\.go:5`}
				specs, _ := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
				Ω(harvestSkips(specs)).Should(Equal([]bool{false, true}))
			})

			It("resolves --skip-file the same way", func() {
				conf.SkipFiles = []string{"file_a:12"}
				specs, _ := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
				Ω(harvestSkips(specs)).Should(Equal([]bool{true, false, false, false}))
			})

			It("resolves --skip-file for a line in a container's setup area", func() {
				conf.SkipFiles = []string{"file_a:10"}
				specs, _ := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
				Ω(harvestSkips(specs)).Should(Equal([]bool{true, true, true, false}))
			})

			It("applies --skip-file to what --focus-file selects", func() {
				conf.FocusFiles = []string{"file_a:7"}
				conf.SkipFiles = []string{"file_a:22"}
				specs, _ := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
				Ω(harvestSkips(specs)).Should(Equal([]bool{false, true, false, true}))
			})
		})

		Context("when configured with a label filter", func() {
			BeforeEach(func() {
				conf.LabelFilter = "(cat || cow) && !fish"
				specs = Specs{
					S(N(ntCon, Label("cat", "dog")), N(ntIt, "A", Label("fish"))),  //skip because fish
					S(N(ntCon, Label("cat", "dog")), N(ntIt, "B", Label("apple"))), //include because has cat and not fish
					S(N(ntCon, Label("dog")), N(ntIt, "C", Label("apple"))),        //skip because no cat or cow
					S(N(ntCon, Label("cow")), N(ntIt, "D", Label("fish"))),         //skip because fish
					S(N(ntCon, Label("cow")), N(ntIt, "E")),                        //include because cow and no fish
					S(N(ntCon, Label("cow")), N(ntIt, "F", Pending)),               //skip because pending
				}
			})

			It("applies the label filters", func() {
				specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
				Ω(harvestSkips(specs)).Should(Equal([]bool{true, false, true, true, false, true}))
				Ω(hasProgrammaticFocus).Should(BeFalse())

			})
		})

		Context("when configured with a label set filter", func() {
			BeforeEach(func() {
				conf.LabelFilter = "Feature: consistsOf {A, B} || Feature: containsAny C"
				specs = Specs{
					S(N(ntCon, Label("Feature:A", "dog")), N(ntIt, "A", Label("fish"))),               //skip because fish no feature:B
					S(N(ntCon, Label("Feature:A", "dog")), N(ntIt, "B", Label("apple", "Feature:B"))), //include because has Feature:A and Feature:B
					S(N(ntCon, Label("Feature:A")), N(ntIt, "C", Label("Feature:B", "Feature:D"))),    //skip because it has Feature:D
					S(N(ntCon, Label("Feature:C")), N(ntIt, "D", Label("fish", "Feature:D"))),         //include because it has Feature:C
					S(N(ntCon, Label("cow")), N(ntIt, "E")),                                           //skip because no Feature:
					S(N(ntCon, Label("Feature:A", "Feature:B")), N(ntIt, "F", Pending)),               //skip because pending
				}
			})

			It("applies the label filters", func() {
				specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
				Ω(harvestSkips(specs)).Should(Equal([]bool{true, false, true, false, true, true}))
				Ω(hasProgrammaticFocus).Should(BeFalse())

			})
		})

		Context("when configured with a label filter that filters on the suite level label", func() {
			BeforeEach(func() {
				conf.LabelFilter = "cat && TopLevelLabel"
				specs = Specs{
					S(N(ntCon, Label("cat", "dog")), N(ntIt, "A", Label("fish"))), //include because cat and suite has TopLevelLabel
					S(N(ntCon, Label("dog")), N(ntIt, "B", Label("apple"))),       //skip because no cat
				}
			})
			It("honors the suite level label", func() {
				specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
				Ω(harvestSkips(specs)).Should(Equal([]bool{false, true}))
				Ω(hasProgrammaticFocus).Should(BeFalse())
			})
		})

		Context("when configured with focus/skip files, focus/skip strings, and label filters", func() {
			BeforeEach(func() {
				specs = Specs{
					S(N("dog", CL("file_a", 1), Label("brown"))),                   //include because "file_:1" is in FocusFiles and "dog" is in FocusStrings and has "brown" label
					S(N("dog", CL("file_a", 1), Label("white"))),                   //skip because does not have "brown" label
					S(N("dog cat", CL("file_b", 3, "file_b", 15), Label("brown"))), //skip because "file_:15-21" is in FocusFiles but "cat" is in SkipStirngs
					S(N("fish", CL("file_b", 17), Label("brown"))),                 //skip because "_b:17" is in SkipFiles, even though "fish" is in FocusStrings
					S(N("biscuit", CL("file_b", 20), Pending, Label("brown"))),     //skip because spec is flagged pending
					S(N("pony", CL("c", 3), Label("brown"))),                       //skip because "c" is not in FocusFiles or FocusStrings
					S(N("goat", CL("d", 17), Label("brown"))),                      //skip because "goat" is in FocusStrings but "d" is not in FocusFiles
				}

				conf.FocusFiles = []string{"file_:1,15-21"}
				conf.SkipFiles = []string{"_b:17"}
				conf.FocusStrings = []string{"goat", "dog", "fish", "biscuit"}
				conf.SkipStrings = []string{"cat"}
				conf.LabelFilter = "brown"
			})

			It("applies all filters", func() {
				specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
				Ω(harvestSkips(specs)).Should(Equal([]bool{false, true, true, true, true, true, true}))
				Ω(hasProgrammaticFocus).Should(BeFalse())
			})
		})

		Context("when configured with focus/skip files, focus/skip strings, and label filters and there is a programmatic focus", func() {
			BeforeEach(func() {
				specs = Specs{
					S(N("dog", CL("file_a", 1), Label("brown"))),                   //skip because "file_:1" is in FocusFiles and "dog" is in FocusStrings and has "brown" label but a different spec has a programmatic focus
					S(N("dog", CL("file_a", 17), Label("brown"), Focus)),           //include because "file_:15-21" is in FocusFiles and "dog" is in FocusStrings and has "brown" label
					S(N("dog", CL("file_a", 1), Label("white"), Focus)),            //skip because does not have "brown" label
					S(N("dog cat", CL("file_b", 3, "file_b", 15), Label("brown"))), //skip because "file_:15-21" is in FocusFiles but "cat" is in SkipStirngs
					S(N("fish", CL("file_b", 17), Label("brown"))),                 //skip because "_b:17" is in SkipFiles, even though "fish" is in FocusStrings
					S(N("biscuit", CL("file_b", 20), Pending, Label("brown"))),     //skip because spec is flagged pending
					S(N("pony", CL("c", 3), Label("brown"))),                       //skip because "c" is not in FocusFiles or FocusStrings
					S(N("goat", CL("d", 17), Label("brown"))),                      //skip because "goat" is in FocusStrings but "d" is not in FocusFiles
				}

				conf.FocusFiles = []string{"file_:1,15-21"}
				conf.SkipFiles = []string{"_b:17"}
				conf.FocusStrings = []string{"goat", "dog", "fish", "biscuit"}
				conf.SkipStrings = []string{"cat"}
				conf.LabelFilter = "brown"
			})

			It("applies all filters", func() {
				specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, suiteLabels, suiteSemVerConstraints, suiteComponentSemVerConstraints, conf)
				Ω(harvestSkips(specs)).Should(Equal([]bool{true, false, true, true, true, true, true, true}))
				Ω(hasProgrammaticFocus).Should(BeTrue())
			})
		})
	})

	Describe("ApplyFocusFailuresToSpecs", func() {
		const reportPath = "/path/report.json"
		const suitePath = "/path/to/suite"
		const description = "Silmarillion Suite"
		var specs Specs

		harvestSkips := func(specs Specs) []bool {
			out := []bool{}
			for _, spec := range specs {
				out = append(out, spec.Skip)
			}
			return out
		}

		specReport := func(state types.SpecState, containerTexts []string, leafText string, file string, line int) types.SpecReport {
			return types.SpecReport{
				ContainerHierarchyTexts: containerTexts,
				LeafNodeType:            types.NodeTypeIt,
				LeafNodeText:            leafText,
				LeafNodeLocation:        types.CodeLocation{FileName: file, LineNumber: line},
				State:                   state,
			}
		}

		failed := func(containerTexts []string, leafText string, file string, line int) types.SpecReport {
			return specReport(types.SpecStateFailed, containerTexts, leafText, file, line)
		}

		suiteReport := func(path string, specReports ...types.SpecReport) types.Report {
			return types.Report{SuitePath: path, SuiteDescription: description, SpecReports: specReports}
		}

		apply := func(reports ...types.Report) (Specs, []string) {
			focusFailures := focusfailures.ForSuite(reports, reportPath, suitePath, description)
			return internal.ApplyFocusFailuresToSpecs(specs, &focusFailures)
		}

		BeforeEach(func() {
			specs = Specs{
				S(N(ntCon, "Books"), N(ntIt, "are long", CL("/path/to/suite/books_test.go", 10))),
				S(N(ntCon, "Books"), N(ntIt, "are short", CL("/path/to/suite/books_test.go", 20))),
				S(N(ntCon, "Shelves"), N(ntIt, "are long", CL("/path/to/suite/shelves_test.go", 10))),
				S(N(ntCon, "Books"), N(ntIt, "are bound", CL("/path/to/suite/books_test.go", 30))),
				S(N(ntCon, "Books"), N(ntIt, "are bound", CL("/path/to/suite/books_test.go", 40))),
			}
		})

		It("does nothing when --focus-failures is not set", func() {
			specs, messages := internal.ApplyFocusFailuresToSpecs(specs, nil)
			Ω(harvestSkips(specs)).Should(Equal([]bool{false, false, false, false, false}))
			Ω(messages).Should(BeEmpty())
		})

		It("runs the spec whose texts and location match a recorded failure", func() {
			specs, messages := apply(suiteReport(suitePath, failed([]string{"Books"}, "are long", "/path/to/suite/books_test.go", 10)))
			Ω(harvestSkips(specs)).Should(Equal([]bool{false, true, true, true, true}))
			Ω(messages).Should(BeEmpty())
		})

		It("matches the container texts and the leaf text separately, not their concatenation", func() {
			specs, _ := apply(suiteReport(suitePath, failed([]string{"Books are"}, "long", "/path/to/suite/books_test.go", 10)))
			Ω(harvestSkips(specs)).Should(Equal([]bool{true, true, true, true, true}))
		})

		It("runs the spec whose text matches a failure whose line moved, when no other spec shares that text", func() {
			specs, messages := apply(suiteReport(suitePath, failed([]string{"Books"}, "are long", "/path/to/suite/books_test.go", 12)))
			Ω(harvestSkips(specs)).Should(Equal([]bool{false, true, true, true, true}))
			Ω(messages).Should(BeEmpty())
		})

		Context("when specs share a text", func() {
			It("runs only the one at the recorded location", func() {
				specs, messages := apply(suiteReport(suitePath, failed([]string{"Books"}, "are bound", "/path/to/suite/books_test.go", 40)))
				Ω(harvestSkips(specs)).Should(Equal([]bool{true, true, true, true, false}))
				Ω(messages).Should(BeEmpty())
			})

			It("runs neither, and warns, when the line moved", func() {
				specs, messages := apply(suiteReport(suitePath, failed([]string{"Books"}, "are bound", "/path/to/suite/books_test.go", 35)))
				Ω(harvestSkips(specs)).Should(Equal([]bool{true, true, true, true, true}))
				Ω(messages).Should(ConsistOf(`--focus-failures: the recorded failure "Books are bound" at /path/to/suite/books_test.go:35 matches several specs in suite "Silmarillion Suite" by text, so it was not rerun because the choice is ambiguous`))
			})
		})

		DescribeTable("counts every failure state as a failure",
			func(state types.SpecState) {
				specs, messages := apply(suiteReport(suitePath, specReport(state, []string{"Books"}, "are short", "/path/to/suite/books_test.go", 20)))
				Ω(harvestSkips(specs)).Should(Equal([]bool{true, false, true, true, true}))
				Ω(messages).Should(BeEmpty())
			},
			Entry("failed", types.SpecStateFailed),
			Entry("panicked", types.SpecStatePanicked),
			Entry("timed out", types.SpecStateTimedout),
			Entry("interrupted", types.SpecStateInterrupted),
			Entry("aborted", types.SpecStateAborted),
		)

		It("ignores specs that passed, were skipped or were pending", func() {
			specs, messages := apply(suiteReport(suitePath,
				specReport(types.SpecStatePassed, []string{"Books"}, "are long", "/path/to/suite/books_test.go", 10),
				specReport(types.SpecStateSkipped, []string{"Books"}, "are short", "/path/to/suite/books_test.go", 20),
				specReport(types.SpecStatePending, []string{"Shelves"}, "are long", "/path/to/suite/shelves_test.go", 10),
			))
			Ω(harvestSkips(specs)).Should(Equal([]bool{true, true, true, true, true}))
			Ω(messages).Should(ConsistOf(`--focus-failures: no failures recorded for suite "Silmarillion Suite" in /path/report.json`))
		})

		It("ignores the failures recorded for other suites", func() {
			specs, messages := apply(
				suiteReport("/path/to/other", failed([]string{"Books"}, "are long", "/path/to/suite/books_test.go", 10)),
				suiteReport(suitePath, failed([]string{"Books"}, "are short", "/path/to/suite/books_test.go", 20)),
			)
			Ω(harvestSkips(specs)).Should(Equal([]bool{true, false, true, true, true}))
			Ω(messages).Should(BeEmpty())
		})

		It("warns about each recorded failure that no spec matches, and runs the rest", func() {
			specs, messages := apply(suiteReport(suitePath,
				failed([]string{"Books"}, "are missing", "/path/to/suite/books_test.go", 50),
				failed([]string{"Books"}, "are short", "/path/to/suite/books_test.go", 20),
				failed([]string{"Shelves", "when full"}, "sag", "/path/to/suite/shelves_test.go", 60),
			))
			Ω(harvestSkips(specs)).Should(Equal([]bool{true, false, true, true, true}))
			Ω(messages).Should(HaveExactElements(
				`--focus-failures: no spec in suite "Silmarillion Suite" matches the recorded failure "Books are missing" at /path/to/suite/books_test.go:50, so it was not rerun`,
				`--focus-failures: no spec in suite "Silmarillion Suite" matches the recorded failure "Shelves when full sag" at /path/to/suite/shelves_test.go:60, so it was not rerun`,
			))
		})

		Context("when the report records no failures for this suite", func() {
			It("runs nothing, and says so", func() {
				specs, messages := apply(suiteReport(suitePath, specReport(types.SpecStatePassed, []string{"Books"}, "are long", "/path/to/suite/books_test.go", 10)))
				Ω(harvestSkips(specs)).Should(Equal([]bool{true, true, true, true, true}))
				Ω(messages).Should(ConsistOf(`--focus-failures: no failures recorded for suite "Silmarillion Suite" in /path/report.json`))
			})

			It("runs nothing when the report has no entry for this suite", func() {
				specs, messages := apply()
				Ω(harvestSkips(specs)).Should(Equal([]bool{true, true, true, true, true}))
				Ω(messages).Should(ConsistOf(`--focus-failures: no failures recorded for suite "Silmarillion Suite" in /path/report.json`))
			})
		})

		Context("when a suite-level node failed", func() {
			It("runs every spec, and says so", func() {
				beforeSuite := specReport(types.SpecStateFailed, nil, "", "/path/to/suite/suite_test.go", 5)
				beforeSuite.LeafNodeType = types.NodeTypeBeforeSuite
				specs, messages := apply(suiteReport(suitePath, beforeSuite, specReport(types.SpecStateSkipped, []string{"Books"}, "are long", "/path/to/suite/books_test.go", 10)))
				Ω(harvestSkips(specs)).Should(Equal([]bool{false, false, false, false, false}))
				Ω(messages).Should(ConsistOf(`--focus-failures: BeforeSuite failed for suite "Silmarillion Suite" in /path/report.json, so every spec in it counts as a failure`))
			})
		})

		Context("when the suite did not run", func() {
			It("runs every spec, and says so", func() {
				report := suiteReport(suitePath)
				report.SpecialSuiteFailureReasons = []string{"Suite did not run because prior suites failed and --keep-going is not set"}
				specs, messages := apply(report)
				Ω(harvestSkips(specs)).Should(Equal([]bool{false, false, false, false, false}))
				Ω(messages).Should(ConsistOf(`--focus-failures: suite "Silmarillion Suite" did not run in /path/report.json (Suite did not run because prior suites failed and --keep-going is not set), so every spec in it counts as a failure`))
			})

			It("gives the first line of a compilation error, without its trailing colon", func() {
				report := suiteReport(suitePath)
				report.SpecialSuiteFailureReasons = []string{"Failed to compile brk:\n\n./brk_test.go:9:2: undefined: nope"}
				_, messages := apply(report)
				Ω(messages).Should(ConsistOf(`--focus-failures: suite "Silmarillion Suite" did not run in /path/report.json (Failed to compile brk), so every spec in it counts as a failure`))
			})

			It("names the suite by its path when it has no description", func() {
				focusFailures := focusfailures.ForSuite([]types.Report{suiteReport(suitePath, specReport(types.SpecStatePassed, []string{"Books"}, "are long", "/path/to/suite/books_test.go", 10))}, reportPath, suitePath, "")
				_, messages := internal.ApplyFocusFailuresToSpecs(specs, &focusFailures)
				Ω(messages).Should(ConsistOf(`--focus-failures: no failures recorded for suite "/path/to/suite" in /path/report.json`))
			})
		})

		Describe("combining with the other filters", func() {
			BeforeEach(func() {
				specs = Specs{
					S(N(ntCon, "Books", Label("fiction")), N(ntIt, "are long", CL("/path/to/suite/books_test.go", 10))),
					S(N(ntCon, "Books", Label("fiction")), N(ntIt, "are short", CL("/path/to/suite/books_test.go", 20))),
					S(N(ntCon, "Books", Label("poetry")), N(ntIt, "are long and lyrical", CL("/path/to/suite/books_test.go", 30))),
					S(N(ntCon, "Books", Label("fiction")), N(ntIt, "are long and pending", Pending, CL("/path/to/suite/books_test.go", 40))),
					S(N(ntCon, "Books", Label("fiction")), N(ntIt, "are long and passing", CL("/path/to/suite/books_test.go", 50))),
				}
			})

			It("runs a spec only if it is a recorded failure and the other filters select it", func() {
				conf := types.SuiteConfig{FocusStrings: []string{"long"}, LabelFilter: "fiction"}
				specs, hasProgrammaticFocus := internal.ApplyFocusToSpecs(specs, description, Labels{}, SemVerConstraints{}, ComponentSemVerConstraints{}, conf)
				Ω(hasProgrammaticFocus).Should(BeFalse())
				specs, messages := internal.ApplyFocusFailuresToSpecs(specs, &focusfailures.Suite{
					ReportPath: reportPath,
					SuitePath:  suitePath,
					SuiteName:  description,
					Failures: []focusfailures.Failure{
						{SuitePath: suitePath, SpecReport: failed([]string{"Books"}, "are long", "/path/to/suite/books_test.go", 10)},             // runs
						{SuitePath: suitePath, SpecReport: failed([]string{"Books"}, "are short", "/path/to/suite/books_test.go", 20)},            // not selected by --focus
						{SuitePath: suitePath, SpecReport: failed([]string{"Books"}, "are long and lyrical", "/path/to/suite/books_test.go", 30)}, // not selected by --label-filter
						{SuitePath: suitePath, SpecReport: failed([]string{"Books"}, "are long and pending", "/path/to/suite/books_test.go", 40)}, // pending
					},
				})
				Ω(harvestSkips(specs)).Should(Equal([]bool{false, true, true, true, true}))
				Ω(messages).Should(BeEmpty())
			})
		})
	})
})
