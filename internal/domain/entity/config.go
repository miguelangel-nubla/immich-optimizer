package entity

import "time"

type Task struct {
	Name       string   `mapstructure:"name"`
	Extensions []string `mapstructure:"extensions"`
	Command    string   `mapstructure:"command"`
	// MotionPhotos says what the command receives when the file is a motion
	// photo. Empty in the tasks file means "use the top-level default";
	// after loading it always holds one of the MotionPhotos* values.
	MotionPhotos string `mapstructure:"motion_photos"`
	// GainMaps says what the task does with an HDR photo (one with a gain
	// map). Empty in the tasks file means "use the top-level default"; after
	// loading it always holds one of the GainMaps* values.
	GainMaps string `mapstructure:"gain_maps"`
	// AcceptLarger is "accept_larger" as written in the tasks file: how much
	// larger than the original the task's result may be and still be used.
	// Larger is that value once the file is loaded.
	AcceptLarger string    `mapstructure:"accept_larger"`
	Larger       Allowance `mapstructure:"-"`
}

// Values of "gain_maps" in the tasks file: what a task does with an HDR
// photo, a JPEG with a gain map (Ultra HDR) that HDR screens use to show it
// brighter.
const (
	// GainMapsKeep passes the file as it is. This is the default.
	GainMapsKeep = "keep"
	// GainMapsDrop passes only the ordinary (SDR) photo.
	GainMapsDrop = "drop"
	// GainMapsSkip does not use the task for HDR photos: the next matching
	// task gets them.
	GainMapsSkip = "skip"
)

// ValidGainMaps reports whether v is one of the GainMaps* values.
func ValidGainMaps(v string) bool {
	return v == GainMapsKeep || v == GainMapsDrop || v == GainMapsSkip
}

// Values of "motion_photos" in the tasks file: what a task command receives
// when the input is a motion photo (a photo with an embedded video).
const (
	// MotionPhotosKeep passes the file as it is. This is the default.
	MotionPhotosKeep = "keep"
	// MotionPhotosDropVideo passes only the photo.
	MotionPhotosDropVideo = "drop_video"
	// MotionPhotosDropPhoto passes only the video.
	MotionPhotosDropPhoto = "drop_photo"
)

// ValidMotionPhotos reports whether v is one of the MotionPhotos* values.
func ValidMotionPhotos(v string) bool {
	return v == MotionPhotosKeep || v == MotionPhotosDropVideo || v == MotionPhotosDropPhoto
}

type Config struct {
	Tasks []Task `mapstructure:"tasks"`
	// Downloads are tasks the proxy runs on an original when it is
	// downloaded, to hand it out in another format.
	Downloads []Task `mapstructure:"downloads"`
	// MotionPhotos is the default for tasks that do not set their own
	// "motion_photos". Empty means MotionPhotosKeep.
	MotionPhotos string `mapstructure:"motion_photos"`
	// GainMaps is the default for tasks that do not set their own
	// "gain_maps". Empty means GainMapsKeep.
	GainMaps string `mapstructure:"gain_maps"`
}

type AppConfig struct {
	ShowVersion bool
	HealthCheck bool
	Mode        string
	BindAddr    string
	// ProxyConvertUploads and ProxyConvertDownloads are false when the
	// proxy passes uploads or downloads through.
	ProxyConvertUploads   bool
	ProxyConvertDownloads bool
	ImmichURL             string
	ImmichAPIKey          string
	// ImmichAPIKeys are all the keys given; ImmichAPIKey is the first one.
	// Library mode works for each key's user.
	ImmichAPIKeys    []string
	ImmichAPIKeyFile string
	WatchDir         string
	UndoneDir        string
	UndoneUnmatched  bool
	AuditLogFile     string
	// Library mode.
	LibraryProfilesDir    string
	LibraryConcurrency    int
	LibraryReadyTimeout   time.Duration
	ConfigFile            string
	MaxConcurrentRequests int
	ImmichTimeout         time.Duration
	TasksTimeout          time.Duration
	ShutdownTimeout       time.Duration
	InotifyBufferSize     int
	LogLevel              string
	Tasks                 *Config
}
