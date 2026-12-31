package db

import "sync"

type workerLifecycle struct {
	stop chan struct{}
	once sync.Once
	wg   sync.WaitGroup
}

func newWorkerLifecycle() workerLifecycle {
	return workerLifecycle{stop: make(chan struct{})}
}

func (w *workerLifecycle) stopAndWait() {
	w.once.Do(func() { close(w.stop) })
	w.wg.Wait()
}

type backgroundWorkers struct {
	queue      compactQueue
	gc         workerLifecycle
	compaction workerLifecycle
}

func newBackgroundWorkers() backgroundWorkers {
	return backgroundWorkers{
		gc:         newWorkerLifecycle(),
		compaction: newWorkerLifecycle(),
	}
}
