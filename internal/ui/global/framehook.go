package global

// The frame hook: a single callback invoked once per
// rendered frame by the application's frame-hook controller
// layer (see internal/ui). All access happens on the UI
// thread, so no synchronisation is needed.
//
// It exists for the play screen's escape menu: opening the
// menu freezes the play scene, which stops the scene's
// fixed updates — the usual driver of the input provider —
// so while the menu is open the play screen registers a
// hook here to keep advancing the provider and polling the
// application operations (the uimapping controls, keyboard
// included) from the render loop instead.
var frameHook func()

// SetFrameHook registers the frame hook; nil clears it.
func SetFrameHook(fn func()) { frameHook = fn }

// FrameHook returns the registered frame hook, if any.
func FrameHook() func() { return frameHook }
