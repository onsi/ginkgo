package internal_test

import (
	"strings"
	"sync"
	"unicode/utf8"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/internal"
)

var _ = Describe("BoundedBuffer", func() {
	// stream is distinct at every position, so a misplaced byte shows
	stream := func(n int) string {
		const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
		b := make([]byte, n)
		for i := range b {
			b[i] = alphabet[(i*7+i/len(alphabet))%len(alphabet)]
		}
		return string(b)
	}

	writeInChunks := func(buffer *internal.BoundedBuffer, s string, chunkSize int) {
		for len(s) > 0 {
			n := min(chunkSize, len(s))
			written, err := buffer.Write([]byte(s[:n]))
			Ω(err).ShouldNot(HaveOccurred())
			Ω(written).Should(Equal(n))
			s = s[n:]
		}
	}

	It("marks dropped output with the number of bytes it dropped", func() {
		Ω(internal.TruncationMarker(1234)).Should(Equal("\n…[1234 bytes truncated, see --output-capture-limit]…\n"))
	})

	Describe("under its limit", func() {
		DescribeTable("holds exactly what was written, however it was written",
			func(length int, chunkSize int) {
				buffer := internal.NewBoundedBuffer(100)
				s := stream(length)
				writeInChunks(buffer, s, chunkSize)
				Ω(buffer.String()).Should(Equal(s))
				Ω(buffer.Bytes()).Should(Equal([]byte(s)))
				Ω(buffer.Len()).Should(Equal(length))
				Ω(buffer.Truncated()).Should(BeFalse())
				for offset := 0; offset <= length; offset++ {
					Ω(buffer.MapOffset(offset)).Should(Equal(offset))
				}
			},
			Entry("nothing", 0, 1),
			Entry("less than half the limit", 30, 7),
			Entry("past half the limit, in single bytes", 70, 1),
			Entry("past half the limit, in one write", 70, 70),
			Entry("exactly the limit, in one write", 100, 100),
			Entry("exactly the limit, in odd chunks", 100, 33),
		)

		It("keeps everything when the limit is 0", func() {
			buffer := internal.NewBoundedBuffer(0)
			s := stream(100_000)
			writeInChunks(buffer, s, 4096)
			Ω(buffer.String()).Should(Equal(s))
			Ω(buffer.Truncated()).Should(BeFalse())
		})
	})

	Describe("over its limit", func() {
		DescribeTable("keeps the first and last halves of the limit, and says how much it dropped in between",
			func(limit int, length int, chunkSize int) {
				buffer := internal.NewBoundedBuffer(limit)
				s := stream(length)
				writeInChunks(buffer, s, chunkSize)
				headLength := limit / 2
				tailLength := limit - headLength
				Ω(buffer.String()).Should(Equal(s[:headLength] + internal.TruncationMarker(length-limit) + s[length-tailLength:]))
				Ω(buffer.Len()).Should(Equal(length))
				Ω(buffer.Truncated()).Should(BeTrue())
			},
			Entry("one byte over, in one write", 100, 101, 101),
			Entry("one byte over, in single bytes", 100, 101, 1),
			Entry("writes that straddle the end of the head", 100, 1000, 33),
			Entry("writes as long as the tail", 100, 1000, 50),
			Entry("writes longer than the tail", 100, 1000, 77),
			Entry("writes longer than the limit", 100, 1000, 333),
			Entry("one write", 100, 1000, 1000),
			Entry("many trips around the tail", 100, 10_000, 7),
			Entry("an odd limit", 101, 1000, 13),
			Entry("a limit of 1", 1, 50, 3),
		)

		It("drops a character that the cut splits, so that it keeps valid UTF-8", func() {
			buffer := internal.NewBoundedBuffer(10)
			// é is two bytes: the head's cut at 5 bytes splits the first, and the tail's 5 bytes start inside the second
			buffer.WriteString("abcdé" + strings.Repeat("-", 20) + "éwxyz")
			Ω(buffer.String()).Should(Equal("abcd" + internal.TruncationMarker(24) + "wxyz"))
			Ω(utf8.ValidString(buffer.String())).Should(BeTrue())
		})

		It("keeps a whole character at either end", func() {
			buffer := internal.NewBoundedBuffer(10)
			buffer.WriteString("abcé" + strings.Repeat("-", 20) + "xyzé")
			Ω(buffer.String()).Should(Equal("abcé" + internal.TruncationMarker(20) + "xyzé"))
		})
	})

	Describe("mapping offsets into what it holds", func() {
		var buffer *internal.BoundedBuffer
		var marker string

		BeforeEach(func() {
			buffer = internal.NewBoundedBuffer(20)
			buffer.WriteString("0123456789" + strings.Repeat("x", 30) + "ABCDEFGHIJ")
			marker = internal.TruncationMarker(30)
		})

		It("leaves an offset into the head alone", func() {
			Ω(buffer.MapOffset(0)).Should(Equal(0))
			Ω(buffer.MapOffset(4)).Should(Equal(4))
			Ω(buffer.MapOffset(10)).Should(Equal(10))
		})

		It("maps an offset into the dropped bytes to the start of the marker", func() {
			for _, offset := range []int{11, 25, 39} {
				Ω(buffer.String()[buffer.MapOffset(offset):]).Should(Equal(marker + "ABCDEFGHIJ"))
			}
		})

		It("maps an offset into the tail to the same byte in what the buffer holds", func() {
			Ω(buffer.String()[:buffer.MapOffset(40)]).Should(Equal("0123456789" + marker))
			Ω(buffer.String()[buffer.MapOffset(43):]).Should(Equal("DEFGHIJ"))
			Ω(buffer.MapOffset(50)).Should(Equal(len(buffer.String())))
		})

		It("never maps past the end", func() {
			Ω(buffer.MapOffset(1000)).Should(Equal(len(buffer.String())))
		})
	})

	Describe("appending another buffer", func() {
		DescribeTable("ends up as if it had been written both streams, when both share a limit",
			func(firstLength int, secondLength int, thirdLength int) {
				first, second, third := stream(firstLength), strings.ToUpper(stream(secondLength)), stream(thirdLength + 3)[3:]
				written := internal.NewBoundedBuffer(40)
				written.WriteString(first + second + third)

				appended := internal.NewBoundedBuffer(40)
				for _, s := range []string{first, second, third} {
					part := internal.NewBoundedBuffer(40)
					part.WriteString(s)
					appended.Append(part)
				}

				Ω(appended.String()).Should(Equal(written.String()))
				Ω(appended.Len()).Should(Equal(written.Len()))
				for offset := 0; offset <= written.Len(); offset++ {
					Ω(appended.MapOffset(offset)).Should(Equal(written.MapOffset(offset)), "offset %d", offset)
				}
			},
			Entry("all short", 5, 10, 5),
			Entry("short in all, long together", 15, 15, 15),
			Entry("a long first part", 100, 5, 5),
			Entry("a long middle part", 5, 100, 5),
			Entry("a long last part", 5, 5, 100),
			Entry("a short last part after long ones", 100, 100, 7),
			Entry("all long", 100, 100, 100),
			Entry("empty parts", 0, 100, 0),
		)

		It("ignores nil", func() {
			buffer := internal.NewBoundedBuffer(40)
			buffer.WriteString("hello")
			buffer.Append(nil)
			Ω(buffer.String()).Should(Equal("hello"))
		})
	})

	It("starts over when reset", func() {
		buffer := internal.NewBoundedBuffer(10)
		buffer.WriteString(stream(100))
		buffer.Reset()
		Ω(buffer.Len()).Should(Equal(0))
		Ω(buffer.String()).Should(BeEmpty())
		buffer.WriteString("hello")
		Ω(buffer.String()).Should(Equal("hello"))
	})

	It("clones into an independent buffer", func() {
		buffer := internal.NewBoundedBuffer(10)
		buffer.WriteString(stream(100))
		clone := buffer.Clone()
		expected := buffer.String()
		buffer.WriteString("more")
		Ω(clone.String()).Should(Equal(expected))
		clone.WriteString("other")
		Ω(buffer.String()).ShouldNot(ContainSubstring("other"))
	})

	It("is safe for concurrent use", func() {
		buffer := internal.NewBoundedBuffer(100)
		wg := &sync.WaitGroup{}
		for range 8 {
			wg.Add(2)
			go func() {
				defer wg.Done()
				for range 500 {
					buffer.WriteString("0123456789")
				}
			}()
			go func() {
				defer wg.Done()
				for range 100 {
					buffer.MapOffset(buffer.Len())
					_ = buffer.String()
					buffer.Clone().Append(buffer)
				}
			}()
		}
		wg.Wait()
		Ω(buffer.Len()).Should(Equal(8 * 500 * 10))
		Ω(buffer.String()).Should(HaveLen(100 + len(internal.TruncationMarker(8*500*10-100))))
	})
})
