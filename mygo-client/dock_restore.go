package main

import (
	"encoding/json"
	"net/url"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"
)

func (scope collectionSelection) location() string {
	return "/collection?" + url.Values{"field": {scope.field}, "id": {scope.id}, "title": {scope.title}}.Encode()
}

func collectionFromLocation(location string) collectionSelection {
	query := dockLocationQuery(location)
	field := query.Get("field")
	if field != "albumId" && field != "artistId" {
		return collectionSelection{}
	}
	return collectionSelection{field: field, id: query.Get("id"), title: query.Get("title")}
}

func (item exploreCollection) location() string {
	return "/chart?" + url.Values{"id": {item.id}, "title": {item.title}, "ranked": {strconv.FormatBool(item.ranked)}}.Encode()
}

func chartFromLocation(location string) exploreCollection {
	query := dockLocationQuery(location)
	return exploreCollection{id: query.Get("id"), title: query.Get("title"), ranked: query.Get("ranked") == "true"}
}

func (review scrapeReviewSelection) location() string {
	return "/scrape-review?" + url.Values{"id": {review.ID}, "queue": review.Queue}.Encode()
}

func reviewFromLocation(location string) *scrapeReviewSelection {
	query := dockLocationQuery(location)
	if id := query.Get("id"); id != "" {
		return &scrapeReviewSelection{ID: id, Queue: query["queue"]}
	}
	return nil
}

func dockLocationQuery(location string) url.Values {
	page, err := url.Parse(location)
	if err != nil {
		return nil
	}
	return page.Query()
}

type dockSnapshot struct {
	Stack []string
}

func decodeDockSnapshot(data []byte) dockSnapshot {
	var saved struct {
		dockSnapshot
		Collection struct{ Field, ID, Title string }
		Chart      struct {
			ID, Title string
			Ranked    bool
		}
		Review *scrapeReviewSelection
	}
	if json.Unmarshal(data, &saved) != nil || len(saved.Stack) > 100 {
		return dockSnapshot{}
	}
	snapshot := saved.dockSnapshot
	for i, location := range snapshot.Stack {
		page, err := url.Parse(location)
		if err != nil || page.IsAbs() || page.Host != "" || dockSection(page.Path) == "" {
			snapshot.Stack = snapshot.Stack[:i]
			break
		}
		// 兼容旧快照，旧数据只为当前详情提供可靠的曲目或分组编号。
		if page.RawQuery == "" && i == len(snapshot.Stack)-1 {
			switch page.Path {
			case "/collection":
				location = (collectionSelection{field: saved.Collection.Field, id: saved.Collection.ID, title: saved.Collection.Title}).location()
			case "/chart":
				location = (exploreCollection{id: saved.Chart.ID, title: saved.Chart.Title, ranked: saved.Chart.Ranked}).location()
			case "/scrape-review":
				if saved.Review != nil {
					location = saved.Review.location()
				}
			}
		}
		if (page.Path == "/collection" && collectionFromLocation(location).id == "") ||
			(page.Path == "/chart" && chartFromLocation(location).id == "") ||
			(page.Path == "/scrape-review" && reviewFromLocation(location) == nil) {
			snapshot.Stack = snapshot.Stack[:i]
			break
		}
		snapshot.Stack[i] = location
	}
	return snapshot
}

func (snapshot dockSnapshot) router() *ui.Router {
	if len(snapshot.Stack) == 0 {
		return newDockRouter("/explore")
	}
	router := newDockRouter(snapshot.Stack[0])
	for _, location := range snapshot.Stack[1:] {
		router.Push(location)
	}
	return router
}

func rememberDockNavigation(saved *dockSnapshot, navigation *ui.Signal[*ui.Router]) {
	type entry struct {
		router        *ui.Router
		location      string
		path          string
		back, forward bool
	}
	stack := slices.Clone(saved.Stack)
	ui.Watch(func() entry {
		router := navigation.Get()
		return entry{router, router.Location(), router.Path(), router.CanGoBack(), router.CanGoForward()}
	}, func(current, previous entry) {
		switch {
		case !current.back:
			stack = []string{current.location}
		case previous.router == nil:
			// 重建后的导航栈已包含恢复的页面。
		case current.location == previous.location:
		case current.path == "/scrape-review" && previous.path == current.path && len(stack) > 0:
			stack[len(stack)-1] = current.location
		case current.forward:
			index := len(stack) - 1
			for index >= 0 && stack[index] != current.location {
				index--
			}
			if index >= 0 {
				stack = stack[:index+1]
			} else {
				stack = append(stack, current.location)
			}
		default:
			stack = append(stack, current.location)
		}
		if len(stack) > 100 {
			stack = stack[len(stack)-100:]
		}
		*saved = dockSnapshot{Stack: stack}
	})
}
