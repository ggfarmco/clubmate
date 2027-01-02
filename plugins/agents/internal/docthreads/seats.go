package docthreads

import (
	"context"
	"os"
	"slices"
	"time"
)

// seatWait is how long a frame waits for the places of its threads. They come with the next frame when the file is slow.
const seatWait = 300 * time.Millisecond

// SeatView is where a passage stands in the version Sum of the document. Of is the version of the thread that the place was led from.
type SeatView struct {
	Sum   string `json:"sum"`
	Of    string `json:"of"`
	Place Seat   `json:"place"`
}

// seated is what a thread in memory knows of its places: the marks of the stored ones, and where the passage stands in the file.
type seated struct {
	key    seatKey
	place  Place
	places []PlaceAt
	now    *SeatView
}

// seatKey changes with the file and with the places of the thread.
type seatKey struct {
	sum    string
	newest PlaceAt
	count  int
}

func (t *Thread) seatKey(sum string) seatKey {
	return seatKey{sum: sum, newest: t.newest(), count: len(t.Places)}
}

// fileMark tells a changed file without a read of it.
type fileMark struct {
	size int64
	at   time.Time
}

func markOf(path string) fileMark {
	info, err := os.Stat(path)
	if err != nil {
		return fileMark{}
	}
	return fileMark{size: info.Size(), at: info.ModTime()}
}

// readMarks is the last version that the places were looked up in, with the marks of its files from before that read: the path that the person
// asked for, and the one that the document really has.
type readMarks struct {
	sum   string
	files map[string]fileMark
}

// sheets are the versions of one pass, each read and parsed once.
type sheets map[string]*sheet

func (s *Service) sheetIn(known sheets, t *Thread, sum string) *sheet {
	if found, ok := known[sum]; ok {
		return found
	}
	text, err := s.readFile(t, versionFile(sum))
	if err != nil {
		// Another thread can have this version.
		return nil
	}
	known[sum] = sheetOf(text)
	return known[sum]
}

// seatIn finds the passage of a thread in the version sum, which is in known. The newest place whose words stand there counts, so a text that
// somebody put back gets its thread again. A passage that a change of this thread took out has its old border, and no lines.
func (s *Service) seatIn(t *Thread, sum string, known sheets) (v SeatView, at span, ok bool) {
	now, newest := known[sum], t.newest()
	for _, p := range slices.Backward(slices.Concat([]PlaceAt{{Sum: t.Version.Sum, Place: t.Place}}, t.Places)) {
		if p.Place.isGone() {
			continue
		}
		seat, at, ok := Seat{}, span{}, false
		if from := s.sheetIn(known, t, p.Sum); from != nil {
			seat, at, ok = stepOf(from, now).followed(from.standing(p.Place))
		} else if at, ok = led(nil, now, p.Place); ok {
			seat, ok = now.seat(p.Place, at, -1)
		}
		if ok {
			return SeatView{Sum: sum, Of: p.Sum, Place: seat}, at, true
		}
	}
	if from := s.sheetIn(known, t, newest.Sum); newest.Place.isGone() && from != nil {
		seat, ok := stepOf(from, now).gone(newest.Place)
		return SeatView{Sum: sum, Of: newest.Sum, Place: seat}, span{}, ok
	}
	return SeatView{}, span{}, false
}

// linesNow are the lines of the passage of a thread in the file as it is now. They are empty when nobody can tell.
func (s *Service) linesNow(ctx context.Context, t *Thread) span {
	now, err := s.current(ctx, t.Workspace, t.Path)
	if err != nil {
		s.ports.Log("find the lines of a passage", err)
		return span{}
	}
	_, at, _ := s.seatIn(t, now.Sum, sheets{now.Sum: sheetOf(now.Text)})
	return at
}

// seats looks the passages of these threads up in the file. A file that is as it was is not read again, so the words of an answer that runs cost
// no read, and no event is needed to see that it changed.
func (s *Service) seats(ctx context.Context, workspace, by, path string, threads []*live) {
	if len(threads) == 0 || s.areSeated(workspace, by, path, threads) {
		return
	}
	ctx = s.ports.After(ctx)
	done := s.looks.Go(seatsKey(workspace, by, path), func() {
		if err := s.seatAll(ctx, workspace, by, path); err != nil {
			s.ports.Log("find the passages of a document", err)
		}
	})
	select {
	case <-done:
	case <-time.After(seatWait):
		go func() {
			<-done
			// After a failed read the next frame tries again, and no frame comes because of it.
			if s.areSeated(workspace, by, path, threads) {
				s.ports.Changed(ctx, workspace, path)
			}
		}()
	}
}

func seatsKey(workspace, by, path string) string { return docKey(workspace, path) + "\x00" + by }

func (s *Service) areSeated(workspace, by, path string, threads []*live) bool {
	s.mu.Lock()
	marks, ok := s.spaces[workspace].read[seatsKey(workspace, by, path)]
	ok = ok && !slices.ContainsFunc(threads, func(l *live) bool { return l.seated.key != l.thread.seatKey(marks.sum) })
	s.mu.Unlock()
	if !ok {
		return false
	}
	for file, mark := range marks.files {
		if markOf(file) != mark {
			return false
		}
	}
	return true
}

func (s *Service) seatAll(ctx context.Context, workspace, by, path string) error {
	// Several frames can have waited for the same look.
	if threads := s.ofDocument(workspace, by, path); s.areSeated(workspace, by, path, threads) {
		return nil
	}
	now, marks, err := s.readMarked(ctx, workspace, path)
	if err != nil {
		return err
	}
	known := sheets{now.Sum: sheetOf(now.Text)}
	for _, l := range s.ofDocument(workspace, by, path) {
		t := s.snapshot(l)
		found := seated{key: t.seatKey(now.Sum), place: s.marked(known, &t, PlaceAt{Sum: t.Version.Sum, Place: t.Place}).Place}
		for _, p := range t.Places {
			found.places = append(found.places, s.marked(known, &t, p))
		}
		if v, _, ok := s.seatIn(&t, now.Sum, known); ok {
			found.now = &v
		}
		s.mu.Lock()
		l.seated = found
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.spaces[workspace].read[seatsKey(workspace, by, path)] = marks
	s.mu.Unlock()
	return nil
}

// readMarked takes the marks before the read: a change that comes meanwhile then gives one more read, and never an old place.
func (s *Service) readMarked(ctx context.Context, workspace, path string) (Text, readMarks, error) {
	marks := readMarks{files: map[string]fileMark{path: markOf(path)}}
	now, err := s.current(ctx, workspace, path)
	if err != nil {
		return Text{}, readMarks{}, err
	}
	if _, ok := marks.files[now.Path]; !ok {
		marks.files[now.Path] = markOf(now.Path)
		if now, err = s.current(ctx, workspace, path); err != nil {
			return Text{}, readMarks{}, err
		}
	}
	marks.sum = now.Sum
	return now, marks, nil
}

// marked gives a place the marks that only its own version can tell.
func (s *Service) marked(known sheets, t *Thread, p PlaceAt) PlaceAt {
	if of := s.sheetIn(known, t, p.Sum); of != nil {
		p.Place = of.standing(p.Place)
	}
	return p
}
