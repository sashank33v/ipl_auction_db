package services

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

var ErrAnalyticsBusy = errors.New("analytics refresh busy")

var analyticsIST = time.FixedZone("IST", 19800)

type AnalyticsRange struct {
	From      time.Time
	Until     time.Time
	StartDate string
	EndDate   string
}

func ParseAnalyticsRange(
	days, from, to string, now time.Time,
) (AnalyticsRange, error) {
	var result AnalyticsRange

	current := now.In(analyticsIST)
	today := time.Date(
		current.Year(), current.Month(), current.Day(),
		0, 0, 0, 0, analyticsIST,
	)

	var start, end time.Time

	if from != "" || to != "" {
		if from == "" || to == "" || days != "" {
			return result, errors.New("provide from and to, or days")
		}

		var err error
		start, err = time.ParseInLocation(
			"2006-01-02", from, analyticsIST,
		)
		if err != nil {
			return result, errors.New("invalid from date")
		}

		end, err = time.ParseInLocation(
			"2006-01-02", to, analyticsIST,
		)
		if err != nil {
			return result, errors.New("invalid to date")
		}
	} else {
		n := 7
		if days != "" {
			var err error
			n, err = strconv.Atoi(days)
			if err != nil || n < 1 || n > 90 {
				return result, errors.New("days must be between 1 and 90")
			}
		}

		end = today
		start = today.AddDate(0, 0, -n+1)
	}

	if end.Before(start) || end.After(today) ||
		end.Sub(start) > 89*24*time.Hour {
		return result, errors.New(
			"date range must contain 1 to 90 days and cannot end in the future",
		)
	}

	return AnalyticsRange{
		From:      start,
		Until:     end.AddDate(0, 0, 1),
		StartDate: start.Format("2006-01-02"),
		EndDate:   end.Format("2006-01-02"),
	}, nil
}

type AnalyticsOverview struct {
	From     string          `json:"from"`
	To       string          `json:"to"`
	Timezone string          `json:"timezone"`
	Data     json.RawMessage `json:"data"`
}

type AdminAnalyticsService struct {
	repo           *repository.AdminAnalyticsRepository
	heartbeatMu    sync.Mutex
	heartbeatAt    map[string]time.Time
	heartbeatSlots chan struct{}
	presence       func() repository.AnalyticsPresence

	overviewMu    sync.Mutex
	overviewAt    time.Time
	overviewKey   string
	overviewCache AnalyticsOverview

	liveMu    sync.Mutex
	liveAt    time.Time
	liveCache repository.AnalyticsLive
}

func NewAdminAnalyticsService(
	repo *repository.AdminAnalyticsRepository,
	presence func() repository.AnalyticsPresence,
) *AdminAnalyticsService {
	return &AdminAnalyticsService{
		repo: repo, presence: presence,
		heartbeatAt: make(map[string]time.Time), heartbeatSlots: make(chan struct{}, 1),
	}
}

func (s *AdminAnalyticsService) Heartbeat(
	ctx context.Context, user string,
) error {
	now := time.Now()
	s.heartbeatMu.Lock()
	if last, ok := s.heartbeatAt[user]; ok && now.Sub(last) < time.Minute {
		s.heartbeatMu.Unlock()
		return nil
	}
	if len(s.heartbeatAt) >= 4096 {
		for id, at := range s.heartbeatAt {
			if now.Sub(at) >= time.Minute {
				delete(s.heartbeatAt, id)
			}
		}
		if len(s.heartbeatAt) >= 4096 {
			s.heartbeatMu.Unlock()
			return ErrAnalyticsBusy
		}
	}
	select {
	case s.heartbeatSlots <- struct{}{}:
	default:
		s.heartbeatMu.Unlock()
		return ErrAnalyticsBusy
	}
	s.heartbeatAt[user] = now
	s.heartbeatMu.Unlock()
	defer func() { <-s.heartbeatSlots }()
	query, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	err := s.repo.Heartbeat(query, user)
	if err != nil {
		s.heartbeatMu.Lock()
		delete(s.heartbeatAt, user)
		s.heartbeatMu.Unlock()
	}
	return err
}

func (s *AdminAnalyticsService) Overview(
	ctx context.Context, period AnalyticsRange,
) (AnalyticsOverview, error) {
	if !s.overviewMu.TryLock() {
		return AnalyticsOverview{}, ErrAnalyticsBusy
	}
	defer s.overviewMu.Unlock()

	key := period.StartDate + ":" + period.EndDate

	if key == s.overviewKey &&
		time.Since(s.overviewAt) < 30*time.Second {
		return s.overviewCache, nil
	}

	query, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	data, err := s.repo.Overview(
		query, period.From, period.Until,
	)
	if err != nil {
		return AnalyticsOverview{}, err
	}

	result := AnalyticsOverview{
		From:     period.StartDate,
		To:       period.EndDate,
		Timezone: "Asia/Kolkata",
		Data:     data,
	}

	s.overviewKey = key
	s.overviewAt = time.Now()
	s.overviewCache = result
	return result, nil
}

func (s *AdminAnalyticsService) Live(
	ctx context.Context,
) (repository.AnalyticsLive, error) {
	if !s.liveMu.TryLock() {
		return repository.AnalyticsLive{}, ErrAnalyticsBusy
	}
	defer s.liveMu.Unlock()

	if !s.liveAt.IsZero() &&
		time.Since(s.liveAt) < 5*time.Second {
		return s.liveCache, nil
	}

	query, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	p := repository.AnalyticsPresence{}
	if s.presence != nil {
		p = s.presence()
	}

	value, err := s.repo.Live(query, p)
	if err != nil {
		return value, err
	}

	s.liveCache = value
	s.liveAt = time.Now()
	return value, nil
}

// Sampling is independent of the auction engine.
// A failure must not terminate or pause an auction.
func (s *AdminAnalyticsService) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()

	failed := false
	var lastPrune time.Time

	for {
		if ctx.Err() != nil {
			return
		}

		query, cancel := context.WithTimeout(ctx, 5*time.Second)
		value, err := s.Live(query)
		if err == nil {
			err = s.repo.RecordSample(query, value)
		}
		cancel()

		if err != nil && !failed && ctx.Err() == nil {
			log.Print("Admin analytics sampling unavailable; check migration and database")
		}
		if err == nil && failed {
			log.Print("Admin analytics sampling recovered")
		}
		failed = err != nil
		if time.Since(lastPrune) >= time.Hour {
			lastPrune = time.Now()
			prune, stop := context.WithTimeout(ctx, 3*time.Second)
			if s.repo.Prune(prune) != nil && ctx.Err() == nil {
				log.Print("Admin analytics retention cleanup unavailable")
			}
			stop()
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
