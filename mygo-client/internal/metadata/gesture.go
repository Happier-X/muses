package metadata

import "muses/mygo-client/internal/contract"

// 每个浮窗独立跟踪一次手势。仅越过阈值的第一帧向子控件发送取消。
type OverlayGesture struct {
	active, moving bool
	rawX, rawY     float32
	x, y           int
}

// 低 48 位为两组非负坐标，高 16 位为宿主需要执行的动作。
func (g *OverlayGesture) Touch(action int, x, y float32, slop, left, top, w, h, sw, sh int) int64 {
	flags := 0
	var point int64
	switch action {
	case 0:
		*g = OverlayGesture{active: true, rawX: x, rawY: y, x: left, y: top}
		flags = contract.TouchBegin
	case 2:
		if g.active {
			pos := OverlayDrag(g.moving, x-g.rawX, y-g.rawY, slop, g.x, g.y, w, h, sw, sh)
			if pos >= 0 {
				flags = contract.TouchMove
				if !g.moving {
					flags |= contract.TouchCancel
				}
				g.moving = true
				point = (pos>>32)<<24 | pos&0xffffff
			}
		}
	case 1, 3:
		flags = contract.TouchEnd
		if g.moving {
			flags |= contract.TouchSave
		}
		g.active = false
	}
	if !g.moving {
		flags |= contract.TouchForward
	}
	if !g.active {
		g.moving = false
	}
	return int64(flags)<<48 | point
}
