package bot

import (
	"context"
	"errors"
	"log"
	"runtime/debug"
	"sync"
	"time"
)

const (
	// wishWorkers is the number of links parsed concurrently. The external
	// parser serialises browser work anyway, so 2 keeps a second chat moving
	// while the first one is in fallback/scrapper code.
	wishWorkers = 2
	// wishQueueCapacity bounds the number of accepted but unfinished jobs
	// (running + waiting). When it is reached, new link updates wait briefly
	// and then receive an explicit "busy, try again" reply.
	wishQueueCapacity = 8
	// wishQueueEnqueueTimeout bounds how long the polling loop waits for a
	// free queue slot before replying to the user with the busy notice.
	wishQueueEnqueueTimeout = 5 * time.Second
)

var errWishQueueClosed = errors.New("wish queue is closed")

// wishJob is a link-processing request handed to the bounded worker pool.
type wishJob struct {
	updateID int
	chatID   int64
	userID   int64
	urls     []string
}

// wishQueue is a bounded worker pool with per-chat FIFO ordering. Jobs for the
// same chat run strictly one after another; jobs for different chats run in
// parallel up to the worker limit. The scheduler goroutine owns the per-chat
// state, so enqueue is safe for concurrent use from the polling loop.
type wishQueue struct {
	workers int
	handler func(context.Context, wishJob)
	// slots bounds accepted-but-unfinished jobs (running + pending).
	slots    chan struct{}
	incoming chan wishJob
	done     chan struct{}
}

func newWishQueue(workers, capacity int, handler func(context.Context, wishJob)) *wishQueue {
	if workers < 1 {
		workers = 1
	}
	if capacity < 1 {
		capacity = 1
	}
	return &wishQueue{
		workers:  workers,
		handler:  handler,
		slots:    make(chan struct{}, capacity),
		incoming: make(chan wishJob, capacity),
		done:     make(chan struct{}),
	}
}

func (q *wishQueue) start(ctx context.Context) {
	go q.run(ctx)
}

// stop waits until the scheduler goroutine has exited. It is safe to call
// after the context passed to start has been cancelled.
func (q *wishQueue) stop() {
	<-q.done
}

// enqueue adds a job if a slot becomes free before ctx expires. It returns
// ctx.Err() (for example context.DeadlineExceeded when the queue is full) or
// errWishQueueClosed when the queue is shutting down.
func (q *wishQueue) enqueue(ctx context.Context, job wishJob) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-q.done:
		return errWishQueueClosed
	case q.slots <- struct{}{}:
	}
	// The queue may have stopped while we were waiting for a slot.
	select {
	case <-q.done:
		<-q.slots
		return errWishQueueClosed
	default:
	}
	if err := ctx.Err(); err != nil {
		<-q.slots
		return err
	}
	select {
	case q.incoming <- job:
		return nil
	case <-ctx.Done():
		<-q.slots
		return ctx.Err()
	case <-q.done:
		<-q.slots
		return errWishQueueClosed
	}
}

func (q *wishQueue) run(ctx context.Context) {
	defer close(q.done)

	pending := make(map[int64][]wishJob)
	active := make(map[int64]bool)
	var ready []int64
	running := 0
	results := make(chan int64, q.workers)
	var wg sync.WaitGroup

	launch := func() {
		for running < q.workers && len(ready) > 0 {
			chatID := ready[0]
			ready = ready[1:]
			jobs := pending[chatID]
			job := jobs[0]
			if len(jobs) == 1 {
				delete(pending, chatID)
			} else {
				pending[chatID] = jobs[1:]
			}
			active[chatID] = true
			running++
			wg.Add(1)
			go func(job wishJob) {
				defer wg.Done()
				defer func() {
					if r := recover(); r != nil {
						log.Printf("telegram bot: panic while processing wish update %d: %v\n%s", job.updateID, r, debug.Stack())
					}
					<-q.slots
					results <- job.chatID
				}()
				q.handler(ctx, job)
			}(job)
		}
	}

	for {
		launch()
		select {
		case <-ctx.Done():
			dropped := len(q.incoming)
			for _, jobs := range pending {
				dropped += len(jobs)
			}
			if dropped > 0 {
				log.Printf("telegram bot: shutdown cancelled %d queued wish job(s) before processing", dropped)
			}
			// In-flight workers observe the cancelled ctx; results are buffered
			// for q.workers entries, so they cannot block on the send below.
			wg.Wait()
			return
		case job := <-q.incoming:
			wasIdle := len(pending[job.chatID]) == 0 && !active[job.chatID]
			pending[job.chatID] = append(pending[job.chatID], job)
			if wasIdle {
				ready = append(ready, job.chatID)
			}
		case chatID := <-results:
			running--
			active[chatID] = false
			if len(pending[chatID]) > 0 {
				ready = append(ready, chatID)
			}
		}
	}
}

// runWishJob is the production handler for queued link messages.
func (s *TelegramBot) runWishJob(ctx context.Context, job wishJob) {
	s.createWishItemsFromUrls(ctx, job.urls, job.userID, job.chatID)
}
