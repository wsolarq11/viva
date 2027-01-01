package process

import (
	"errors"
	"io"
	"os"
	"sync"
)

type streamCopy struct {
	run  func() error
	done chan error
}
type streams struct {
	child    [3]*os.File
	owned    []*os.File
	readers  []*os.File
	copies   []streamCopy
	outputMu sync.Mutex
}

func (s *streams) prepare(c Command) error {
	s.child[0] = c.Stdin
	if c.Stdin == nil {
		file, err := s.null(os.O_RDONLY)
		if err != nil {
			return err
		}
		s.child[0] = file
	}
	if err := s.output(1, c.Stdout); err != nil {
		return err
	}
	return s.output(2, c.Stderr)
}

func (s *streams) null(flag int) (*os.File, error) {
	file, err := os.OpenFile(os.DevNull, flag, 0)
	if err == nil {
		s.owned = append(s.owned, file)
	}
	return file, err
}

type serializedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (w serializedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.w.Write(p)
}

func (s *streams) output(index int, w io.Writer) error {
	if w == nil {
		file, err := s.null(os.O_WRONLY)
		s.child[index] = file
		return err
	}
	if file, ok := w.(*os.File); ok {
		s.child[index] = file
		return nil
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	s.child[index] = writer
	s.owned = append(s.owned, writer)
	s.readers = append(s.readers, reader)
	s.copies = append(s.copies, streamCopy{done: make(chan error, 1), run: func() error {
		_, err := io.Copy(serializedWriter{&s.outputMu, w}, reader)
		return errors.Join(err, reader.Close())
	}})
	return nil
}

func (s *streams) closeChildren() error {
	var result error
	for _, file := range s.owned {
		result = errors.Join(result, file.Close())
	}
	s.owned = nil
	return result
}

func (s *streams) abort() error {
	result := s.closeChildren()
	for _, file := range s.readers {
		result = errors.Join(result, file.Close())
	}
	return result
}

func (s *streams) start(kill func() error) {
	for _, copy := range s.copies {
		go func() {
			err := copy.run()
			if err != nil {
				err = errors.Join(err, kill())
			}
			copy.done <- err
		}()
	}
}
func (s *streams) wait() error {
	var result error
	for _, copy := range s.copies {
		result = errors.Join(result, <-copy.done)
	}
	s.copies, s.readers = nil, nil
	s.child = [3]*os.File{}
	return result
}
