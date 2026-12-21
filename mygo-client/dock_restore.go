package main

import (
	"encoding/json"
	"net/url"
	"slices"

	"github.com/egoist/mygo/ui"
)

type dockSnapshot struct {
	Stack      []string
	Collection struct{ Field, ID, Title string }
	Chart      struct {
		ID, Title string
		Ranked    bool
	}
	Review *scrapeReviewSelection
}

func decodeDockSnapshot(data []byte) dockSnapshot {
	var snapshot dockSnapshot
	if json.Unmarshal(data, &snapshot) != nil || len(snapshot.Stack) > 100 {
		return dockSnapshot{}
	}
	for i, location := range snapshot.Stack {
		page, err := url.Parse(location)
		if err != nil || page.IsAbs() || page.Host != "" || dockSection(page.Path) == "" {
			snapshot.Stack = snapshot.Stack[:i]
			break
		}
		if (page.Path == "/collection" && (snapshot.Collection.ID == "" || (snapshot.Collection.Field != "albumId" && snapshot.Collection.Field != "artistId"))) ||
			(page.Path == "/chart" && snapshot.Chart.ID == "") ||
			(page.Path == "/scrape-review" && (snapshot.Review == nil || snapshot.Review.ID == "")) {
			snapshot.Stack = snapshot.Stack[:i]
			break
		}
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

func rememberDockNavigation(saved *dockSnapshot, navigation *ui.Signal[*ui.Router], selected *ui.Signal[collectionSelection], chart *ui.Signal[exploreCollection], review *ui.Signal[*scrapeReviewSelection]) {
	type entry struct {
		router        *ui.Router
		location      string
		back, forward bool
		collection    collectionSelection
		chart         exploreCollection
		review        *scrapeReviewSelection
	}
	stack := slices.Clone(saved.Stack)
	ui.Watch(func() entry {
		router := navigation.Get()
		return entry{router, router.Location(), router.CanGoBack(), router.CanGoForward(), selected.Get(), chart.Get(), review.Get()}
	}, func(current, previous entry) {
		switch {
		case !current.back:
			stack = []string{current.location}
		case previous.router == nil:
			// 重建后的导航栈已包含恢复的页面。
		case current.location == previous.location:
			// 审核可能在同一个页面内切换曲目。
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
		snapshot := dockSnapshot{Stack: stack, Review: current.review}
		collection := current.collection
		snapshot.Collection.Field, snapshot.Collection.ID, snapshot.Collection.Title = collection.field, collection.id, collection.title
		item := current.chart
		snapshot.Chart.ID, snapshot.Chart.Title, snapshot.Chart.Ranked = item.id, item.title, item.ranked
		*saved = snapshot
	})
}
