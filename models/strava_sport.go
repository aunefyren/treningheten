package models

// StravaSportVariant is how a Strava sport type without an activity type of its own maps
// onto one: the parent type's Strava name and the tag that keeps the variant visible.
type StravaSportVariant struct {
	Parent string
	Tag    string
}

// StravaSportVariants maps Strava sport types that are a variant of another one onto their
// parent. A Zwift ride or a trail run is still a ride or a run, so it keeps the parent's best
// efforts, cadence, pace and statistics, and the variant becomes a Strava-managed tag. A sport
// type with an activity type of its own (Action.StravaName) is matched first and never looked
// up here; EBikeRide has its own type, so assisted speeds stay out of Bicycling.
var StravaSportVariants = map[string]StravaSportVariant{
	"VirtualRide":       {Parent: "Ride", Tag: TagVirtual},
	"VirtualRun":        {Parent: "Run", Tag: TagVirtual},
	"TrailRun":          {Parent: "Run", Tag: TagTrail},
	"GravelRide":        {Parent: "Ride", Tag: TagGravel},
	"MountainBikeRide":  {Parent: "Ride", Tag: TagMTB},
	"EMountainBikeRide": {Parent: "EBikeRide", Tag: TagMTB},
	"VirtualRow":        {Parent: "Rowing", Tag: TagVirtual},
}

// StravaHevyCatalogSports maps Strava sport types without a curated activity type onto the
// Hevy catalog type for the same activity (sport type → Hevy template id), so an imported
// HIIT session or climbing day lands where a Hevy one does instead of on the generic Workout.
// The catalog is only seeded when Hevy is enabled; without it these fall back to Workout.
// Catalog rows get no StravaName: these sports have no cadence, pace or best efforts to drive.
var StravaHevyCatalogSports = map[string]string{
	"HighIntensityIntervalTraining": "023947AB", // HIIT
	"StairStepper":                  "4377A52C", // Stair Machine (Steps)
	"RockClimbing":                  "E23F1F2B", // Climbing
	"IceSkate":                      "24A809EF", // Skating
	"InlineSkate":                   "24A809EF", // Skating
}

// VirtualStravaSports are the sport types recorded in a virtual world (Zwift and the like):
// their GPS trace is a fictional map, so the heatmap leaves them out.
var VirtualStravaSports = []string{"VirtualRide", "VirtualRun", "VirtualRow"}

// IsRideSport reports whether a Strava sport type is ridden on a bike: those whose trainer
// flag means an indoor trainer. The same set tracks the ride best efforts.
func IsRideSport(sport string) bool {
	return rideBestEffortSports[sport] || sport == "EMountainBikeRide"
}
