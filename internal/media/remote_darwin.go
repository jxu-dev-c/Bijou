package media

import (
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// RemoteCommand names the MPRemoteCommandCenter commands Bijou handles.
type RemoteCommand string

const (
	Play     RemoteCommand = "playCommand"
	Pause    RemoteCommand = "pauseCommand"
	Toggle   RemoteCommand = "togglePlayPauseCommand"
	Previous RemoteCommand = "previousTrackCommand"
	Next     RemoteCommand = "nextTrackCommand"
	Seek     RemoteCommand = "changePlaybackPositionCommand"
)

type NowPlaying struct {
	Title, Artist                string
	Duration, Position, Rate     float64
	Paused, Live, Previous, Next bool
}

type remoteTarget struct {
	command, token objc.ID
}

// Remote owns the application's MediaPlayer handlers. Update and Close run
// on the main thread. MediaPlayer may deliver commands on another thread.
type Remote struct {
	center                                                  objc.ID
	targets                                                 map[RemoteCommand]remoteTarget
	title, artist, duration, elapsed, rate, live, mediaType objc.ID
}

func NewRemote(handle func(RemoteCommand, float64)) (*Remote, error) {
	defer autorelease()()
	lib, err := purego.Dlopen("/System/Library/Frameworks/MediaPlayer.framework/MediaPlayer", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, err
	}
	r := &Remote{targets: make(map[RemoteCommand]remoteTarget)}
	var copyID func(*objc.ID, uintptr, uintptr) uintptr
	purego.RegisterLibFunc(&copyID, purego.RTLD_DEFAULT, "memcpy")
	for name, key := range map[string]*objc.ID{
		"MPMediaItemPropertyTitle":                    &r.title,
		"MPMediaItemPropertyArtist":                   &r.artist,
		"MPMediaItemPropertyPlaybackDuration":         &r.duration,
		"MPNowPlayingInfoPropertyElapsedPlaybackTime": &r.elapsed,
		"MPNowPlayingInfoPropertyPlaybackRate":        &r.rate,
		"MPNowPlayingInfoPropertyIsLiveStream":        &r.live,
		"MPNowPlayingInfoPropertyMediaType":           &r.mediaType,
	} {
		address, err := purego.Dlsym(lib, name)
		if err != nil {
			return nil, err
		}
		copyID(key, address, unsafe.Sizeof(*key))
	}
	r.center = objc.ID(objc.GetClass("MPNowPlayingInfoCenter")).Send(sel("defaultCenter"))
	commands := objc.ID(objc.GetClass("MPRemoteCommandCenter")).Send(sel("sharedCommandCenter"))
	for _, action := range []RemoteCommand{Play, Pause, Toggle, Previous, Next, Seek} {
		cmd := commands.Send(sel(string(action)))
		cmd.Send(sel("setEnabled:"), false)
		block := objc.NewBlock(func(_ objc.Block, event objc.ID) int {
			var seconds float64
			if action == Seek {
				seconds = objc.Send[float64](event, sel("positionTime"))
			}
			handle(action, seconds)
			return 0 // MPRemoteCommandHandlerStatusSuccess
		})
		token := cmd.Send(sel("addTargetWithHandler:"), block)
		block.Release()
		r.targets[action] = remoteTarget{cmd, token.Send(sel("retain"))}
	}
	return r, nil
}

const (
	mpPlaying = 1
	mpPaused  = 2
	mpStopped = 3
)

// Update publishes an anchor for macOS to advance at Rate. A nil item
// relinquishes playback, including the keys, until another video opens.
func (r *Remote) Update(p *NowPlaying) {
	defer autorelease()()
	for action, t := range r.targets {
		enabled := p != nil
		if enabled {
			switch action {
			case Previous:
				enabled = p.Previous
			case Next:
				enabled = p.Next
			case Seek:
				enabled = !p.Live && p.Duration > 0
			}
		}
		t.command.Send(sel("setEnabled:"), enabled)
	}
	if p == nil {
		r.center.Send(sel("setPlaybackState:"), mpStopped)
		r.center.Send(sel("setNowPlayingInfo:"), objc.ID(0))
		return
	}
	info := objc.ID(clsDict).Send(sel("dictionary"))
	put := func(key, value objc.ID) { info.Send(sel("setObject:forKey:"), value, key) }
	number := func(v float64) objc.ID { return objc.ID(clsNumber).Send(sel("numberWithDouble:"), v) }
	put(r.title, nsString(p.Title))
	put(r.artist, nsString(p.Artist))
	put(r.rate, number(p.Rate))
	put(r.mediaType, nsInt(2)) // MPNowPlayingInfoMediaTypeVideo
	put(r.live, nsBool(p.Live))
	if !p.Live {
		put(r.elapsed, number(p.Position))
		if p.Duration > 0 {
			put(r.duration, number(p.Duration))
		}
	}
	r.center.Send(sel("setNowPlayingInfo:"), info)
	state := mpPlaying
	if p.Paused {
		state = mpPaused
	}
	r.center.Send(sel("setPlaybackState:"), state)
}

func (r *Remote) Close() {
	r.Update(nil)
	for _, t := range r.targets {
		t.command.Send(sel("removeTarget:"), t.token)
		t.token.Send(sel("release"))
	}
}
