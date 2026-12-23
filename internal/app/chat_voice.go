package app

import (
	"context"
	"encoding/binary"
	"net/url"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/jxu-dev-c/Bijou/internal/aisub"
	"github.com/jxu-dev-c/Bijou/internal/media"
)

type chatVoice struct {
	cfg    aisub.Config
	cancel context.CancelFunc
	finish func()
	pcm    []int16
	name   string
}

func (s *chatThread) cancelVoice() {
	if s.voice != nil && s.voice.cancel != nil {
		s.voice.cancel()
	}
	s.voice = nil
}

func (a *app) voiceButton(c *ui.Context) {
	s := a.chat.chatThread
	if !roundButton(c.Key("voice"), iconMic, "语音输入", false, true).Clicked() {
		return
	}
	cfg := a.aiSub.cfg.Normalized()
	cfg.TranslateMode = aisub.TranslateOff
	if !cfg.Ready() {
		a.toast = "请先在设置的 AI 字幕中配置语音识别"
		return
	}
	s.voice = &chatVoice{cfg: cfg}
}

func (a *app) voiceControls(c *ui.Context) {
	s := a.chat.chatThread
	v := s.voice
	ui.Row(c.Key("voice-controls")).Grow(1).Gap(4).AlignItems(ui.Center).Children(func() {
		if roundButton(c.Key("cancel"), iconClose, "取消语音输入", false, true).Clicked() {
			s.cancelVoice()
			return
		}
		switch {
		case v.pcm != nil:
			u, _ := url.Parse(v.cfg.BaseURL)
			label := v.name + " → " + u.Host
			ui.Text(c, tl(label)).FontSize(12).TextColor(pal.text).Grow(1).Shrink(1).MinWidth(0).SingleLine().Tooltip(tl(label))
			if panelPill(c.Key("transcribe"), "转写", false).Clicked() {
				a.transcribeVoice()
			}
		case v.cancel == nil:
			if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
				if panelPill(c.Key("record"), "开始录音", false).Clicked() {
					a.startVoice("")
				}
			}
			if panelPill(c.Key("paste"), "粘贴 WAV", false).Clicked() {
				paths, err := mygo.Clipboard.ReadFiles()
				if err != nil || len(paths) != 1 || !strings.EqualFold(filepath.Ext(paths[0]), ".wav") {
					a.toast = "请先复制一个 WAV 音频文件"
					return
				}
				a.startVoice(paths[0])
			}
		case v.finish != nil:
			ui.Text(c, tl("录音中…")).TextColor(pal.text).Grow(1)
			if roundButton(c.Key("finish"), iconCheck, "结束录音", true, true).Clicked() {
				v.finish()
				v.finish = nil
			}
		default:
			ui.Spinner(c).Size(iconMD, iconMD)
			ui.Text(c, tl("正在转写…")).TextColor(pal.text)
		}
	})
}

func (a *app) startVoice(path string) {
	s := a.chat.chatThread
	v := s.voice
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
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
	v.cancel = cancel
	v.name = filepath.Base(path)
	if path == "" {
		v.name = tl("录音")
	}
	args := []string{"-protocol_whitelist", "file", "-f", "wav", "-i", path}
	if path == "" {
		args = []string{"-f", "pulse", "-i", "default"}
		if runtime.GOOS == "darwin" {
			args = []string{"-f", "avfoundation", "-i", ":default"}
		}
	}
	cmd := exec.CommandContext(ctx, bin, append(args, "-t", "60", "-ac", "1", "-ar", strconv.Itoa(media.SubtitleSampleRate), "-f", "s16le", "pipe:1")...)
	if path == "" {
		input, e := cmd.StdinPipe()
		if e != nil {
			s.cancelVoice()
			a.toast = "无法录音，请检查麦克风权限"
			return
		}
		v.finish = func() { _, _ = input.Write([]byte("q")); input.Close() }
	}
	go func() {
		defer cancel()
		data, err := cmd.Output()
		a.post(func() {
			if s.voice != v {
				return
			}
			if err != nil || len(data) < media.SubtitleSampleRate/2 {
				s.voice = nil
				a.toast = "无法录音，请检查麦克风权限"
				if path != "" {
					a.toast = "无法读取 WAV 音频"
				}
				return
			}
			v.finish = nil
			v.pcm = make([]int16, len(data)/2)
			binary.Decode(data, binary.LittleEndian, v.pcm)
		})
	}()
}

func (a *app) transcribeVoice() {
	s := a.chat.chatThread
	v := s.voice
	pcm := v.pcm
	v.pcm = nil
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	v.cancel = cancel
	go func() {
		defer cancel()
		text, err := aisub.Dictate(ctx, v.cfg, pcm)
		a.post(func() {
			if s.voice != v {
				return
			}
			s.voice = nil
			switch {
			case err != nil:
				a.toast = "语音转写失败，请检查 AI 字幕设置"
			case text == "":
				a.toast = "没有识别到语音"
			default:
				s.input += text
			}
			a.chat.focus = true
		})
	}()
}
