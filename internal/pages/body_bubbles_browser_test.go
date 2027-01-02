//go:build integration

package pages_test

import "testing"

// In every room in which bubbles of one line leave the top free for why nothing
// runs, the bubbles that are taken leave it free too, with fewer lines if need be.
func TestBubblesTakeFewerLinesToLeaveTheTopToTheWords(t *testing.T) {
	t.Parallel()
	url, _ := worldWithRows(t, orderTitles, 0)
	w := watch(t, url)
	w.Resize(1440, 900)
	w.Wait(`document.querySelectorAll(".branches .title").length === 7 && (() => {
		const size = titleSize();
		const titles = scene.body.map(titleOf);
		const across = 700;
		const wide = Math.floor(widestTitle * size / 12);
		const line = titles.map((title) => {
			const words = wordsIn(title.trim().split(/\s+/), size, wide, 1);
			return {width: words.width + 1.7 * size, height: words.height + 1.2 * size};
		});
		let rooms = 0;
		for (let down = 150; down <= 500; down += 4) {
			const core = {x: across / 2, y: down / 2, r: .18 * Math.min(across, down)};
			if (!growBubbles(core, line, across, down, aloft).clear) continue;
			rooms++;
			if (fitBubbles(core, titles, across, down, size).some((b) => b.y - b.height / 2 < aloft - .1)) return false;
		}
		return rooms > 0;
	})()`)
}
