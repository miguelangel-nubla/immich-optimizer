package entity

type ProcessResult struct {
	ProcessedFilePath string
	ProcessedFilename string
	OriginalSize      int64
	ProcessedSize     int64
	Cleanup           func()
	// Task is the name of the task that produced the output, and
	// TaskCommand its command as written in the tasks file.
	Task        string
	TaskCommand string
	// MotionPhotos is the task's motion photo setting when the input was a
	// motion photo that was split for it ("drop_video" or "drop_photo").
	MotionPhotos string
	// GainMapDropped is true when the input was an HDR photo whose gain map
	// was removed for the task (gain_maps: drop).
	GainMapDropped bool
	// AcceptLarger is the task's "accept_larger": how much larger than the
	// original its result may be and still be used.
	AcceptLarger Allowance
}

// Accepted reports whether the result is used in place of the original: it
// is smaller, or no larger than its task accepts. This is the one place
// that decides it, for the choice between tasks and for every mode.
func (r *ProcessResult) Accepted() bool {
	return r.AcceptLarger.Accepts(r.OriginalSize, r.ProcessedSize)
}
