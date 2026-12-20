package dashboard

// Columns is the width of the grid, in cells.
const Columns = 12

// Pos is the position of a block on the grid, from 0.
type Pos struct{ Col, Row int }

// Place gives the position of each block and the total height. It is the filling of a CSS grid of 12 columns with
// grid-auto-flow: row and no dense: each block, in order, takes the first position after the one of the previous
// block (same row and further right, then the following rows) where its W columns and H rows are free; it never goes
// back before the previous block. The page (lot 3) applies exactly this rule.
func Place(blocks []Block) (rows int, pos []Pos) {
	var taken [][Columns]bool
	grow := func(n int) {
		for len(taken) < n {
			taken = append(taken, [Columns]bool{})
		}
	}
	free := func(c, r, w, h int) bool {
		grow(r + h)
		for y := r; y < r+h; y++ {
			for x := c; x < c+w; x++ {
				if taken[y][x] {
					return false
				}
			}
		}
		return true
	}
	curC, curR := 0, 0
	for _, b := range blocks {
		w, h := max(1, min(b.W, Columns)), max(1, b.H)
		placed := false
		for r := curR; !placed; r++ {
			c0 := 0
			if r == curR {
				c0 = curC
			}
			for c := c0; c+w <= Columns; c++ {
				if free(c, r, w, h) {
					for y := r; y < r+h; y++ {
						for x := c; x < c+w; x++ {
							taken[y][x] = true
						}
					}
					pos = append(pos, Pos{Col: c, Row: r})
					curC, curR = c+w, r
					placed = true
					break
				}
			}
		}
	}
	return len(taken), pos
}
