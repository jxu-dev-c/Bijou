package app

import (
	"context"
	"encoding/binary"
	"io"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/aisub"
	"github.com/jxu-dev-c/Bijou/internal/media"
)

const voiceSupported = runtime.GOOS == "darwin" || runtime.GOOS == "linux"

type chatVoice struct {
	autoSend    bool               // only the top-right gem records and sends directly
	startedFull bool               // window state when the gem opened the microphone
	cancel      context.CancelFunc // discard recording or transcript
	stop        context.CancelFunc // end capture and transcribe
	levels      [40]float32
}

func (s *chatThread) cancelVoice() {
	if s.voice != nil {
		s.voice.cancel()
		s.voice.finishCapture()
		s.voice = nil
	}
}

// Stop listening and restore playback before waiting for the transcript.
// A manual stop and the capture timeout can both reach here on the UI thread.
func (v *chatVoice) finishCapture() {
	if stop := v.stop; stop != nil {
		v.stop = nil
		stop()
	}
}

func (a *app) beginVoice(autoSend bool, cancel, stop context.CancelFunc) *chatVoice {
	v := &chatVoice{cancel: cancel, stop: stop, autoSend: autoSend}
	a.chat.voice = v
	if autoSend {
		v.startedFull = a.fullScreen()
		a.chat.open = true
		v.stop = func() {
			stop()
			a.refreshVolume()
		}
		a.refreshVolume()
	}
	return v
}

func (a *app) voiceButton(c *ui.Context) {
	if !voiceSupported {
		return
	}
	if !roundButton(c.Key("voice"), iconMic, "语音输入", false, true).Clicked() {
		return
	}
	a.startVoice(false)
}

func (a *app) startVoice(autoSend bool) {
	s := a.chat.chatThread
	if s.busy || s.voice != nil || autoSend && !a.chatInCapsule() {
		return
	}
	cfg := a.aiSub.cfg.Normalized()
	cfg.TranslateMode = aisub.TranslateOff
	if !cfg.Ready() {
		a.toast = "请先在设置的 AI 字幕中配置语音识别"
		return
	}
	bin, err := exec.LookPath("ffmpeg")
	if err != nil && runtime.GOOS == "darwin" {
		for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
			if bin, err = exec.LookPath(filepath.Join(dir, "ffmpeg")); err == nil {
				break
			}
		}
	}
	if err != nil {
		a.toast = "语音输入需要安装 FFmpeg"
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	capture, stop := context.WithTimeout(ctx, time.Minute)
	v := a.beginVoice(autoSend, cancel, stop)
	go func() {
		defer cancel()
		defer stop()
		format, device := "pulse", "default"
		if runtime.GOOS == "darwin" {
			format, device = "avfoundation", ":default"
		}
		cmd := exec.CommandContext(capture, bin, "-nostdin", "-f", format, "-i", device, "-ac", "1", "-ar", strconv.Itoa(media.SubtitleSampleRate), "-f", "s16le", "-flush_packets", "1", "pipe:1")
		out, err := cmd.StdoutPipe()
		if err == nil {
			err = cmd.Start()
		}
		var pcm []int16
		if err == nil {
			pcm = readVoice(out, func(level float32) {
				a.post(func() {
					if s.voice == v && v.stop != nil {
						copy(v.levels[:], v.levels[1:])
						v.levels[len(v.levels)-1] = level
					}
				})
			})
			if len(pcm) >= media.SubtitleSampleRate*60 {
				stop()
			}
			err = cmd.Wait()
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil && capture.Err() == nil {
			a.post(func() {
				if s.voice == v {
					a.dismissVoice(s)
					a.toast = "无法录音，请检查麦克风权限"
				}
			})
			return
		}
		a.transcribeVoice(ctx, s, v, cfg, pcm)
	}()
}

// readVoice measures each 50 ms of mono PCM from the same stream we transcribe.
func readVoice(r io.Reader, level func(float32)) []int16 {
	const frame = media.SubtitleSampleRate / 20
	var buf [frame * 2]byte
	var pcm []int16
	for len(pcm) < media.SubtitleSampleRate*60 {
		n, err := io.ReadFull(r, buf[:])
		if n >= 2 {
			var samples [frame]int16
			block := samples[:n/2]
			binary.Decode(buf[:n], binary.LittleEndian, block)
			pcm = append(pcm, block...)
			level(aisub.VoiceLevel(block))
		}
		if err != nil {
			break
		}
	}
	return pcm
}

func (a *app) dismissVoice(s *chatThread) {
	if s.voice.autoSend {
		a.chat.open = false
	} else {
		a.chat.focus = true
	}
	s.cancelVoice()
}

func (a *app) transcribeVoice(ctx context.Context, s *chatThread, v *chatVoice, cfg aisub.Config, pcm []int16) {
	a.post(func() {
		if s.voice == v {
			v.finishCapture()
		}
	})
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	text, err := aisub.Dictate(ctx, cfg, pcm)
	a.post(func() {
		if s.voice != v {
			return
		}
		a.dismissVoice(s)
		if v.autoSend && !a.chatInCapsule() {
			return
		}
		switch {
		case err != nil:
			a.toast = "语音转写失败，请检查 AI 字幕设置"
		case text == "":
			a.toast = "没有识别到语音"
		case v.autoSend:
			if _, ok := a.chat.runtime(); !ok {
				a.toast = "没有找到 Agent"
				return
			}
			s.send(a, text, true)
		default:
			s.input += text
		}
	})
}

func (a *app) voiceControls(c *ui.Context) {
	s := a.chat.chatThread
	v := s.voice
	ui.Row(c.Key("voice-controls")).Grow(1).Gap(8).AlignItems(ui.Center).Children(func() {
		if roundButton(c.Key("cancel"), iconClose, "取消语音输入", false, true).Clicked() {
			a.dismissVoice(s)
			if v.autoSend {
				a.chat.capsule.readyUntil = c.Now().Add(chatCapsuleStay)
			}
			return
		}
		if v.stop == nil {
			if !v.autoSend {
				ui.Spinner(c).Size(iconMD, iconMD)
			}
			ui.Text(c, tl("正在转写…")).Role(ui.RoleStatus).TextColor(onOff(v.autoSend, vid.text, pal.text))
			return
		}
		ui.Row(c.Key("wave")).Height(roundSize).Grow(1).Shrink(1).MinWidth(0).Gap(2).AlignItems(ui.Center).Label(tl("录音中…")).Children(func() {
			for i, h := range v.levels {
				bar := ui.Box(c.Key(i)).Grow(1).Basis(0).Radius(2).Background(pal.accent)
				bar.Height(bar.AnimateTo("level", 3+22*h, ui.Animation{Duration: 50 * time.Millisecond}))
			}
		})
		if !v.autoSend && roundButton(c.Key("finish"), iconStop, "结束录音", true, true).Clicked() {
			v.finishCapture()
		}
	})
}
