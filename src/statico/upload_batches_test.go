package statico

import (
	"fmt"
	"testing"
)

// batches groups files for sending at the largest sizes, as when there are plenty of them.
func batches(files []HashedFile) [][]HashedFile {
	return splitBatches(files, batchFiles, batchBytes)
}

func TestBatchesGroupFilesForSending(t *testing.T) {
	small := func(n int) []HashedFile {
		out := make([]HashedFile, n)
		for i := range out {
			out[i] = HashedFile{LocalFile: LocalFile{Path: fmt.Sprintf("f%d", i), Size: 10}}
		}
		return out
	}
	if got := batches(small(0)); len(got) != 0 {
		t.Fatalf("no files, no batches: %v", got)
	}
	if got := batches(small(5)); len(got) != 1 || len(got[0]) != 5 {
		t.Fatalf("5 small files are one batch: %v", got)
	}
	if got := batches(small(4500)); len(got) != 3 || len(got[0]) != 2000 || len(got[2]) != 500 {
		t.Fatalf("4500 small files are 3 batches: %d", len(got))
	}
	// a 5 MiB file shares an archive with the small ones around it
	mixed := append(small(3), HashedFile{LocalFile: LocalFile{Path: "big", Size: 5 << 20}})
	mixed = append(mixed, small(2)...)
	if got := batches(mixed); len(got) != 1 || len(got[0]) != 6 {
		t.Fatalf("one archive of 6 files: %v", got)
	}
	// a file above the byte limit is an archive of its own
	huge := append(small(2), HashedFile{LocalFile: LocalFile{Path: "huge", Size: batchBytes + 1}})
	huge = append(huge, small(1)...)
	got := batches(huge)
	if len(got) != 3 || len(got[1]) != 1 || got[1][0].Path != "huge" {
		t.Fatalf("a huge file is alone: %v", got)
	}
}

func TestBatchesForSharesTheFilesOverTheWorkers(t *testing.T) {
	small := func(n int, size int64) []HashedFile {
		out := make([]HashedFile, n)
		for i := range out {
			out[i] = HashedFile{LocalFile: LocalFile{Path: fmt.Sprintf("f%d", i), Size: size}}
		}
		return out
	}
	// a few thousand small files are shared over the workers, not one big archive
	if got := batchesFor(small(4000, 10)); len(got) != 8 || len(got[0]) != 500 {
		t.Fatalf("4000 small files = %d archives, the first of %d", len(got), len(got[0]))
	}
	// 150 files of 120 KiB (17.6 MiB, like a built website) go in several archives of 4 MiB or more
	if got := batchesFor(small(150, 120<<10)); len(got) < 3 || len(got) > 8 {
		t.Fatalf("a built website = %d archives", len(got))
	}
	// a handful stays one archive: a request to every one costs more than it saves
	if got := batchesFor(small(30, 10)); len(got) != 1 {
		t.Fatalf("30 files = %d archives", len(got))
	}
	// nothing is lost or reordered
	var n int
	for _, unit := range batchesFor(small(4001, 10)) {
		n += len(unit)
	}
	if n != 4001 {
		t.Fatalf("files in archives = %d", n)
	}
}

func TestSizeOfFilesAddsTheSizes(t *testing.T) {
	if got := sizeOfFiles(nil); got != 0 {
		t.Fatalf("no files weigh %d", got)
	}
	list := []HashedFile{{LocalFile: LocalFile{Size: 10}}, {LocalFile: LocalFile{Size: 5}}, {LocalFile: LocalFile{Size: 0}}}
	if got := sizeOfFiles(list); got != 15 {
		t.Fatalf("size = %d, want 15", got)
	}
}
