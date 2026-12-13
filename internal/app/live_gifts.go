package app

import (
	"errors"
	"fmt"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

type liveGiftPanel struct {
	loading, sending, unconfirmed bool
	scroll                        ui.ScrollState
	items                         []dy.LiveGift
	selected                      dy.LiveGift
	message                       string
	load                          func() ([]dy.LiveGift, error)
	send                          func(dy.LiveGift) error
}

func (a *app) openLiveGifts(chat *liveRoomView) {
	panel := &chat.gifts
	a.pushPage(pageGifts)
	if panel.loading || panel.sending || panel.unconfirmed {
		return
	}
	panel.items, panel.selected = nil, dy.LiveGift{}
	panel.message = ""
	if panel.load == nil {
		panel.message = "直播间还没准备好"
		return
	}
	panel.loading = true
	load := panel.load
	go func() {
		gifts, err := load()
		a.post(func() {
			if a.liveChat != chat {
				return
			}
			panel.loading = false
			if err != nil {
				panel.message = err.Error()
				return
			}
			panel.items = gifts
		})
	}()
}

func (a *app) confirmLiveGift(chat *liveRoomView) {
	panel := &chat.gifts
	if a.liveChat != chat || !a.signedIn || !chat.signedIn || !a.onPage(pageGifts) || panel.sending || panel.unconfirmed || panel.send == nil || panel.selected.ID == 0 {
		return
	}
	gift := panel.selected
	panel.sending, panel.message = true, ""
	send := panel.send
	go func() {
		err := send(gift)
		a.post(func() {
			panel.sending, panel.selected = false, dy.LiveGift{}
			if err != nil {
				panel.unconfirmed = errors.Is(err, dy.ErrLiveGiftUnconfirmed)
				panel.items = nil
				panel.message = err.Error()
			} else {
				panel.message = fmt.Sprintf("已送出 %s ×1", gift.Name)
			}
			if a.liveChat != chat || !a.onPage(pageGifts) {
				a.toast = panel.message
			}
		})
	}()
}

func (a *app) liveGiftPage(c *ui.Context) {
	chat := a.liveChat
	if chat == nil || !a.isShortVideo() {
		a.dropPage(pageGifts)
		return
	}
	cur := a.cur()
	if cur.idx >= len(cur.list) || cur.list[cur.idx].v.Live != chat.room {
		a.dropPage(pageGifts)
		return
	}
	p := &chat.gifts
	a.pageBody(c, "live-gifts", "送礼给 "+cur.list[cur.idx].v.Author, 560, func(panel ui.Element) {
		panel.Padding(20).Gap(12)
		if p.loading {
			ui.Text(c, tl("正在读取礼物…")).TextColor(pal.muted)
			return
		}
		if p.message != "" {
			ui.Text(c, tl(p.message)).FontSize(13).TextColor(pal.text)
		}
		if p.unconfirmed {
			return
		}
		if p.selected.ID != 0 {
			ui.Text(c, tl(fmt.Sprintf("%s ×1 · 扣除 %d 钻", p.selected.Name, p.selected.Price))).FontSize(15).TextColor(commentLinkColor)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c.Key("cancel"), tl("取消")).Disabled(p.sending).Clicked() {
					p.selected = dy.LiveGift{}
				}
				if ui.Button(c.Key("confirm"), tl(onOff(p.sending, "发送中…", "确认送出"))).Disabled(p.sending).Clicked() {
					a.confirmLiveGift(chat)
				}
			})
			return
		}
		if len(p.items) == 0 {
			if ui.Button(c.Key("reload"), tl("刷新礼物")).Clicked() {
				a.openLiveGifts(chat)
			}
			return
		}
		ui.Scroll(c.Key("list")).TrackScroll(&p.scroll).Grow(1).MinHeight(0).Children(func() {
			for _, gift := range p.items {
				label := fmt.Sprintf("%s · %d 钻", gift.Name, gift.Price)
				if ui.Button(c.Key(fmt.Sprint(gift.ID)), tl(label)).Height(32).Margin(0, 0, 4, 0).Disabled(p.send == nil).Clicked() {
					p.selected, p.message = gift, ""
				}
			}
		})
	})
}
