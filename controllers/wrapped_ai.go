package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/logger"
	"github.com/aunefyren/treningheten/middlewares"
	"github.com/aunefyren/treningheten/models"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// The AI summary of the year in review (docs/wrapped.md#ai-summary). It is a separate request
// from GET /wrapped so the slow generation never holds up the story: the page asks for it on
// load and fills in its slide when the answer arrives.

// wrappedAITimeout bounds one generation. A small local model on a CPU can take a while.
const wrappedAITimeout = 2 * time.Minute

var (
	// wrappedAICache holds one summary per user and year, keyed "<userID>|<year>". The hash is
	// of the prompt and payload, so a past year is generated once and the running year again only when
	// its facts change.
	wrappedAICache   = make(map[string]ollamaCacheEntry)
	wrappedAICacheMu sync.RWMutex
)

const wrappedSystemPrompt = `You write the closing words of a "year in review" for a workout tracking app. You are given a JSON object with the user's first name, the year, "period" (which part of the year the facts cover), and "facts": true sentences about the user's training year, written to the user.

RULES:
- Use only the facts. Never add an activity, number, date, record or event that is not in them, and never change a number.
- Describe the time span exactly as "period" does. Only say "so far" when "period" says the year isn't over.
- Pick the three facts that are most remarkable. Do not list everything.

OUTPUT: One paragraph of 3 or 4 short sentences, at most 80 words, speaking to the user as "you". End on an encouraging note about the next year. Warm and celebratory, light humour welcome. Plain text only: no markdown, no lists, no emojis. Reply in English.`

// wrappedAIPayload is what the model gets: the year as finished sentences, most important
// first. A small model phrases sentences well but misreads nested numbers ("percentile 100",
// a "calendar" object), so nothing is left for it to interpret.
type wrappedAIPayload struct {
	UserFirstName string `json:"user_first_name"`
	Year          int    `json:"year"`
	// Period is a phrase rather than a flag: small models ignored a year_is_over boolean.
	Period string   `json:"period"`
	Facts  []string `json:"facts"`
}

// buildWrappedAIPayload writes the year in review as facts: units attached, dates written out,
// nothing for the model to convert, count or compare.
func buildWrappedAIPayload(w models.WrappedYear, firstName string) wrappedAIPayload {
	var facts []string
	add := func(format string, args ...any) { facts = append(facts, fmt.Sprintf(format, args...)) }

	if w.Totals.Workouts > 0 {
		add("You logged %s on %s.", pluralize(w.Totals.Workouts, "workout", "workouts"), pluralize(w.Totals.ActiveDays, "different day", "different days"))
	}
	if w.Totals.DurationSeconds != nil {
		add("That added up to %s of training.", formatAIDuration(*w.Totals.DurationSeconds))
	}
	if distances := formatAmounts(w.Totals.Distances); len(distances) > 0 {
		add("You covered %s.", joinAnd(distances))
	}
	if w.Previous != nil {
		changes := []string{
			changePhrase("workouts", w.Totals.Workouts, w.Previous.Workouts),
			changePhrase("active days", w.Totals.ActiveDays, w.Previous.ActiveDays),
		}
		if w.Totals.DurationSeconds != nil && w.Previous.DurationSeconds != nil {
			changes = append(changes, changePhrase("time", int(*w.Totals.DurationSeconds), int(*w.Previous.DurationSeconds)))
		}
		add("Compared with the same part of %d: %s.", w.Year-1, joinAnd(changes))
	}
	if g := w.Group; g != nil {
		// Like the slide, only a standing worth celebrating is told.
		if g.Percentile >= 100 {
			add("You worked out more than anyone else on the app.")
		} else if g.Percentile >= 50 {
			add("You worked out more than %d%% of the other people on the app.", g.Percentile)
		}
	}
	if r := w.Records; r != nil {
		add("You broke %s, and %d of them still stand as your best ever.", pluralize(r.Count, "personal record", "personal records"), r.AllTimeCount)
		var best []string
		for _, record := range r.Top {
			best = append(best, fmt.Sprintf("%s in %s, %s", strings.ToLower(record.Label), record.ActionName, formatAIRecordValue(record.Key, record.Kind, record.Current)))
		}
		if len(best) > 0 {
			add("Your best new records: %s.", strings.Join(best, "; "))
		}
	}
	if c := w.Calendar; c != nil && c.BusiestMonth > 0 {
		add("Your busiest month was %s, with %d workouts.", time.Month(c.BusiestMonth), c.BusiestMonthCount)
		add("You trained most on %ss.", time.Weekday(c.FavouriteWeekday))
		add("You worked out %d days in a row at most, and in %d weeks in a row.", c.LongestDayStreak, c.LongestWeekStreak)
	}
	if m := w.Mix; m != nil {
		var top []string
		for _, item := range m.Top {
			text := fmt.Sprintf("%s (%s", item.Name, pluralize(item.Activities, "time", "times"))
			if item.DurationSeconds > 0 {
				text += ", " + formatAIDuration(item.DurationSeconds)
			}
			top = append(top, text+")")
		}
		if len(top) > 0 {
			add("Your top activities were %s.", joinAnd(top))
		}
		if m.NewActivity != nil {
			add("You tried %s for the first time, on %s.", m.NewActivity.Name, formatAIDate(m.NewActivity.FirstDate))
		}
	}
	if d := w.Distance; d != nil && d.Longest != nil {
		add("Your longest distance was %s %s, %s on %s.", formatAINumber(d.Longest.Value), d.Longest.Unit, d.Longest.ActionName, formatAIDate(d.Longest.Date))
	}
	if s := w.Strength; s != nil {
		add("You lifted %s in total, over %d sets and %d reps.", joinAnd(formatAmounts(s.Volume)), s.Sets, int(math.Round(s.Repetitions)))
		if s.Heaviest != nil {
			add("Your heaviest set was %s.", formatAIBest(*s.Heaviest))
		}
	}
	if e := w.Effort; e != nil {
		if e.MaxHeartrate != nil {
			add("Your highest heart rate was %s bpm, during %s on %s.", formatAINumber(e.MaxHeartrate.Value), e.MaxHeartrate.ActionName, formatAIDate(e.MaxHeartrate.Date))
		}
		if e.ElevationGainM != nil {
			add("You climbed %s m in total.", formatAINumber(*e.ElevationGainM))
		}
		if h := e.Hardest; h != nil {
			add("Your hardest workout was %s on %s: %s at %d bpm on average.", h.ActionName, formatAIDate(h.Date), formatAIDuration(h.DurationSeconds), h.AvgHeartrate)
		}
	}
	if s := w.Seasons; s != nil {
		add("In the seasons you were in (%s), you reached the weekly goal in %d of %d weeks (%d%%), with a longest streak of %s in one season.", joinAnd(s.Seasons), s.WeeksMet, s.WeeksJudged, s.PercentMet, pluralize(s.BestStreak, "week", "weeks"))
		if s.SickLeaveWeeks > 0 {
			add("You took sick leave for %s.", pluralize(s.SickLeaveWeeks, "week", "weeks"))
		}
		if s.SpinsWon > 0 {
			add("You won the prize on the wheel %s.", pluralize(s.SpinsWon, "time", "times"))
		}
		if s.SpinsLost > 0 {
			add("You had to spin the wheel %s for missing your goal.", pluralize(s.SpinsLost, "time", "times"))
		}
	}
	if a := w.Achievements; a != nil && len(a.Items) > 0 {
		var names []string
		for _, item := range a.Items {
			name := `"` + item.Name + `"`
			if item.Times > 1 {
				name += fmt.Sprintf(" (%d times)", item.Times)
			}
			names = append(names, name)
		}
		earned := pluralize(a.Count, "achievement", "achievements")
		if len(a.Items) < a.Count {
			earned += fmt.Sprintf(" (%d different)", len(a.Items))
		}
		add("You earned %s: %s.", earned, joinAnd(names))
	}
	if s := w.Soundtrack; s != nil {
		minutes := int((s.ListeningTime + s.SpokenTime) / 60)
		text := fmt.Sprintf("You listened to %d minutes of music and audio while working out", minutes)
		if s.TopArtist != nil {
			text += fmt.Sprintf("; your top artist was %s, with %d plays", s.TopArtist.Title, s.TopArtist.Count)
		}
		if s.TopTrack != nil {
			text += ", and your top song " + s.TopTrack.Title
			if s.TopTrack.Artist != "" {
				text += " by " + s.TopTrack.Artist
			}
		}
		facts = append(facts, text+".")
	}
	for _, fact := range w.FunFacts {
		if text := formatAIFunFact(fact); text != "" {
			facts = append(facts, text)
		}
	}
	if g := w.Group; g != nil && g.Twin != nil {
		add("Your training twin is %s, who worked out on %d of the same days as you.", g.Twin.User.FirstName, g.Twin.SharedDays)
	}
	// Last, so it has the lowest priority, and worded so the model can't fold it into the
	// training totals above.
	if side := wrappedAISideFact(w.Side); side != "" {
		facts = append(facts, side)
	}

	period := fmt.Sprintf("the whole of %d (the year is over)", w.Year)
	if w.SoFar {
		period = fmt.Sprintf("%d so far (the year isn't over yet)", w.Year)
	}
	return wrappedAIPayload{UserFirstName: firstName, Year: w.Year, Period: period, Facts: facts}
}

// wrappedAISideFact describes the workouts that don't count toward the goal, or "" without any.
func wrappedAISideFact(side *models.WrappedSide) string {
	if side == nil {
		return ""
	}
	if side.DurationSeconds != nil {
		amount := formatAIDuration(*side.DurationSeconds)
		if side.Top != nil && side.OtherTypes == 0 {
			return fmt.Sprintf("Separately from your training, you also logged %s of %s, which you don't count toward your goal.", amount, side.Top.Name)
		}
		if side.Top != nil {
			return fmt.Sprintf("Separately from your training, you also logged %s of other activity, mostly %s, which you don't count toward your goal.", amount, side.Top.Name)
		}
		return fmt.Sprintf("Separately from your training, you also logged %s of other activity, which you don't count toward your goal.", amount)
	}
	workouts := pluralize(side.Workouts, "other workout", "other workouts")
	if side.Top != nil {
		return fmt.Sprintf("Separately from your training, you also logged %s, mostly %s, which you don't count toward your goal.", workouts, side.Top.Name)
	}
	return fmt.Sprintf("Separately from your training, you also logged %s, which you don't count toward your goal.", workouts)
}

// joinAnd writes "a", "a and b", "a, b and c".
func joinAnd(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// changePhrase writes a year-on-year change as "workouts up 20%", "time down 5%" or
// "active days the same".
func changePhrase(what string, now int, before int) string {
	change := percentChange(now, before)
	switch {
	case change > 0:
		return fmt.Sprintf("%s up %d%%", what, change)
	case change < 0:
		return fmt.Sprintf("%s down %d%%", what, -change)
	}
	return what + " the same"
}

func percentChange(now int, before int) int {
	if before == 0 {
		return 0
	}
	return int(math.Round(float64(now-before) * 100 / float64(before)))
}

func formatAmounts(amounts []models.UnitAmount) []string {
	var out []string
	for _, amount := range amounts {
		out = append(out, formatAINumber(amount.Amount)+" "+amount.Unit)
	}
	return out
}

// formatAINumber writes a number with at most one decimal and no trailing ".0".
func formatAINumber(value float64) string {
	return strconv.FormatFloat(math.Round(value*10)/10, 'f', -1, 64)
}

func formatAIDate(date time.Time) string {
	return date.Format("2 January")
}

// formatAIDuration writes seconds as "2 h 5 min" or "45 min".
func formatAIDuration(seconds models.Seconds) string {
	minutes := (seconds + 30) / 60
	if minutes < 60 {
		return fmt.Sprintf("%d min", minutes)
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("%d h", minutes/60)
	}
	return fmt.Sprintf("%d h %d min", minutes/60, minutes%60)
}

func formatAIBest(best models.WrappedBest) string {
	text := formatAINumber(best.Value) + " " + best.Unit
	if best.Reps != nil {
		text += " × " + formatAINumber(*best.Reps)
	}
	return text + ", " + best.ActionName
}

func formatAIRecordValue(key string, kind string, entry models.PersonalRecordEntry) string {
	switch kind {
	case "time":
		// A best effort, where the seconds matter: "24:05" or "1:52:10".
		seconds := int64(math.Round(entry.Value))
		if seconds >= 3600 {
			return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
		}
		return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
	case "duration":
		return formatAIDuration(models.Seconds(entry.Value))
	case "elevation":
		return formatAINumber(entry.Value) + " m"
	case "reps":
		return formatAINumber(entry.Value) + " reps"
	case "weight":
		text := formatAINumber(entry.Value) + " " + entry.Unit
		if key == recordHeaviestSet && entry.Reps != nil {
			text += " × " + formatAINumber(*entry.Reps)
		}
		return text
	}
	return formatAINumber(entry.Value) + " " + entry.Unit
}

func formatAIClock(minutesAfterMidnight float64) string {
	minutes := int(minutesAfterMidnight)
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}

// formatAIFunFact writes a fun fact as a sentence; unknown keys are left out.
func formatAIFunFact(fact models.WrappedFunFact) string {
	on := ""
	if fact.Date != nil {
		on = ", on " + formatAIDate(*fact.Date)
	}
	switch fact.Key {
	case "earliest_workout":
		return "Your earliest workout started at " + formatAIClock(fact.Value) + on + "."
	case "latest_workout":
		return "Your latest workout started at " + formatAIClock(fact.Value) + on + "."
	case "new_years_day":
		return "You worked out on New Year's Day."
	case "christmas_eve":
		return "You worked out on Christmas Eve."
	case "weekday_person":
		text := "You are a " + time.Weekday(int(fact.Value)).String() + " person"
		if fact.Share != nil {
			text += fmt.Sprintf(": %d%% of your workouts were on a %s", *fact.Share, time.Weekday(int(fact.Value)))
		}
		return text + "."
	case "longest_workout":
		return "Your longest workout lasted " + formatAIDuration(models.Seconds(fact.Value)) + on + "."
	case "busiest_week":
		return fmt.Sprintf("Your busiest week had %d workouts.", int(fact.Value))
	}
	return ""
}

// wrappedAIMaxSentences caps the summary. Small models ignore length limits in the prompt, and
// the slide only has room for a paragraph.
const wrappedAIMaxSentences = 5

// tidySummary keeps the first maxSentences sentences of a model reply and capitalises the
// start of each one (small models sometimes write everything in lower case).
func tidySummary(text string, maxSentences int) string {
	runes := []rune(strings.TrimSpace(text))
	sentences := 0
	capitalise := true
	for i, r := range runes {
		// Only the first character of a sentence: one that starts with a number stays as it is.
		if capitalise && !unicode.IsSpace(r) {
			runes[i] = unicode.ToUpper(r)
			capitalise = false
		}
		if (r == '.' || r == '!' || r == '?') && (i+1 == len(runes) || unicode.IsSpace(runes[i+1])) {
			sentences++
			if sentences == maxSentences {
				return string(runes[:i+1])
			}
			capitalise = true
		}
	}
	return string(runes)
}

// generateWrappedSummary returns the AI summary of one user's year, from the cache when the
// facts haven't changed since it was written.
func generateWrappedSummary(ctx context.Context, userID uuid.UUID, year int, now time.Time) (string, error) {
	if err := ollamaConfigError(); err != nil {
		return "", err
	}

	in, err := loadWrappedInputs(userID, year, now)
	if err != nil {
		return "", errors.New("failed to load year in review: " + err.Error())
	}
	wrapped := buildWrapped(year, now, in)
	if wrapped.Empty {
		return "", nil
	}

	user, err := database.GetUserInformation(userID)
	if err != nil {
		return "", errors.New("failed to get user: " + err.Error())
	}

	payloadBytes, err := json.Marshal(buildWrappedAIPayload(wrapped, user.FirstName))
	if err != nil {
		return "", err
	}
	payload := string(payloadBytes)
	// The prompt is part of the hash, so a changed prompt writes the summaries again.
	hash := ollamaPayloadHash(wrappedSystemPrompt + payload)
	key := userID.String() + "|" + strconv.Itoa(year)

	wrappedAICacheMu.RLock()
	entry, found := wrappedAICache[key]
	wrappedAICacheMu.RUnlock()
	if found && entry.hash == hash {
		return entry.message, nil
	}

	ctx, cancel := context.WithTimeout(ctx, wrappedAITimeout)
	defer cancel()
	summary, err := ollamaChat(ctx, wrappedSystemPrompt, payload)
	if err != nil {
		return "", err
	}
	summary = tidySummary(summary, wrappedAIMaxSentences)
	if summary == "" {
		return "", errors.New("Ollama returned an empty summary")
	}

	wrappedAICacheMu.Lock()
	wrappedAICache[key] = ollamaCacheEntry{hash: hash, message: summary}
	wrappedAICacheMu.Unlock()
	return summary, nil
}

// APIGetWrappedAI returns the AI summary of the year in review: GET /api/auth/wrapped/ai?year=.
// An empty year has no summary (an empty string); the page only asks when Ollama is enabled.
func APIGetWrappedAI(context *gin.Context) {
	if !requireWrappedEnabled(context) {
		return
	}

	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify user ID."})
		context.Abort()
		return
	}

	now := time.Now()
	year, ok := wrappedYearFromQuery(context, now)
	if !ok {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid year. Use a year from " + strconv.Itoa(wrappedMinYear) + " up to this year."})
		context.Abort()
		return
	}

	if err := ollamaConfigError(); err != nil {
		context.JSON(http.StatusNotFound, gin.H{"error": "The AI summary is not enabled on this server."})
		context.Abort()
		return
	}

	// The request's own context, not the *gin.Context (see APIGetOllamaFrontPageMessageForUser).
	summary, err := generateWrappedSummary(context.Request.Context(), userID, year, now)
	if err != nil {
		logger.Log.Info("Failed to write the year in review summary. Error: " + err.Error())
		context.JSON(http.StatusBadGateway, gin.H{"error": "Failed to write the summary."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"summary": strings.TrimSpace(summary), "message": "Summary written."})
}
