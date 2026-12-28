package handler

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
	"go.uber.org/zap"
)

// reviewDistributionBucket is the count of reviews at a single star rating.
type reviewDistributionBucket struct {
	Rating int `json:"rating"`
	Count  int `json:"count"`
}

// reviewSentimentBreakdown counts reviews by derived sentiment label.
type reviewSentimentBreakdown struct {
	Positive int `json:"positive"`
	Neutral  int `json:"neutral"`
	Negative int `json:"negative"`
}

// reviewSummary is a single review in the report's `recent` list. JSON keys are
// aligned with the shared Flutter model (text/date, not body/review_date).
type reviewSummary struct {
	ID        string `json:"id"`
	AppID     string `json:"app_id"`
	Author    string `json:"author"`
	Rating    int    `json:"rating"`
	Text      string `json:"text"`
	Date      string `json:"date"`
	Sentiment string `json:"sentiment"`
	Location  string `json:"location"`
	TimeUsing string `json:"time_using"`
}

// reviewsReport is the full JSON contract for the Reviews report.
type reviewsReport struct {
	AvgRating    float64                    `json:"avgRating"`
	TotalReviews int                        `json:"totalReviews"`
	Distribution []reviewDistributionBucket `json:"distribution"`
	Sentiment    reviewSentimentBreakdown   `json:"sentiment"`
	Recent       []reviewSummary            `json:"recent"`
}

// maxRecentReviews caps the number of reviews returned in the report's `recent` list.
const maxRecentReviews = 12

// GetReviewsReport returns the aggregate Reviews report for an app.
// GET /api/v1/apps/{appID}/reports/reviews?format=csv
func (h *ReviewHandler) GetReviewsReport(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	reviews, err := h.reviewRepo.FindAllByAppID(r.Context(), app.ID)
	if err != nil {
		writeReviewRepoError(r.Context(), w, "FindAllByAppID", err)
		return
	}

	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		writeReviewsCSV(r.Context(), w, reviews)
		return
	}

	report := buildReviewsReport(r.Context(), reviews)

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(report); err != nil {
		logging.FromContext(r.Context()).Error("reviews encode report failed", zap.Error(err))
	}
}

// writeReviewRepoError logs a repository failure and responds 503. The review repo
// has no not-found sentinel — every error is an infrastructure failure (ADR-042).
func writeReviewRepoError(ctx context.Context, w http.ResponseWriter, op string, err error) {
	logging.FromContext(ctx).Error("reviews repo error", zap.String("op", op), zap.Error(err))
	apierror.WriteStatus(w, http.StatusServiceUnavailable, "service temporarily unavailable")
}

// validRating reports whether a star rating is in the valid 1–5 range.
func validRating(rating int) bool { return rating >= 1 && rating <= 5 }

// buildReviewsReport aggregates the average rating, star distribution, sentiment
// breakdown and the most-recent reviews. Reviews are assumed pre-sorted by
// review date descending (as returned by FindAllByAppID). Reviews with an
// out-of-range rating (malformed scrape) are excluded from every aggregate and
// logged, so a corrupt value can't silently skew the numbers or make the bucket
// counts disagree with totalReviews.
func buildReviewsReport(ctx context.Context, reviews []*entity.AppReview) reviewsReport {
	distByRating := map[int]int{}
	sentiment := reviewSentimentBreakdown{}
	var ratingSum, validCount int

	for _, rev := range reviews {
		if !validRating(rev.Rating) {
			logging.FromContext(ctx).Warn("reviews skipping out-of-range rating", zap.Int("rating", rev.Rating), zap.String("review_id", rev.ID.String()))
			continue
		}
		validCount++
		ratingSum += rev.Rating
		distByRating[rev.Rating]++
		switch deriveSentiment(rev.Rating) {
		case "positive":
			sentiment.Positive++
		case "neutral":
			sentiment.Neutral++
		default:
			sentiment.Negative++
		}
	}

	avgRating := 0.0
	if validCount > 0 {
		avgRating = float64(ratingSum) / float64(validCount)
	}

	// Always emit all five star buckets, ordered 5 → 1, count 0 when absent.
	distribution := make([]reviewDistributionBucket, 0, 5)
	for rating := 5; rating >= 1; rating-- {
		distribution = append(distribution, reviewDistributionBucket{
			Rating: rating,
			Count:  distByRating[rating],
		})
	}

	recent := make([]reviewSummary, 0, maxRecentReviews)
	for _, rev := range reviews {
		if !validRating(rev.Rating) {
			continue
		}
		if len(recent) >= maxRecentReviews {
			break
		}
		recent = append(recent, reviewSummary{
			ID:        rev.ID.String(),
			AppID:     rev.AppID.String(),
			Author:    rev.Author,
			Rating:    rev.Rating,
			Text:      rev.Body,
			Date:      rev.ReviewDate.Format(dateLayout),
			Sentiment: deriveSentiment(rev.Rating),
			Location:  rev.Location,
			TimeUsing: rev.TimeUsing,
		})
	}

	return reviewsReport{
		AvgRating:    avgRating,
		TotalReviews: validCount,
		Distribution: distribution,
		Sentiment:    sentiment,
		Recent:       recent,
	}
}

// writeReviewsCSV writes ALL reviews as a CSV attachment. Uses encoding/csv so
// free-text bodies with commas/quotes/newlines stay a single column.
func writeReviewsCSV(ctx context.Context, w http.ResponseWriter, reviews []*entity.AppReview) {
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="reviews.csv"`)

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"author", "rating", "reviewDate", "location", "timeUsing", "sentiment", "source", "body"})
	for _, rev := range reviews {
		_ = cw.Write([]string{
			rev.Author,
			strconv.Itoa(rev.Rating),
			rev.ReviewDate.Format(dateLayout),
			rev.Location,
			rev.TimeUsing,
			deriveSentiment(rev.Rating),
			rev.Source,
			rev.Body,
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		logging.FromContext(ctx).Error("reviews write CSV failed", zap.Error(err))
	}
}
