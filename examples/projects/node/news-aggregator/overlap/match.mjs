// Character edits between two titles, keeping only one row of the distance matrix.
function distance(a, b) {
  const row = Array.from({ length: b.length + 1 }, (_, i) => i);
  for (let i = 1; i <= a.length; i++) {
    let diagonal = row[0];
    row[0] = i;
    for (let j = 1; j <= b.length; j++) {
      const above = row[j];
      const replace = diagonal + Number(a[i - 1] !== b[j - 1]);
      row[j] = Math.min(above + 1, row[j - 1] + 1, replace);
      diagonal = above;
    }
  }
  return row[b.length];
}

export function closestHeadlines({ nytimes, guardian }) {
  const letters = title => Array.from(title.trim().toLowerCase().normalize());
  const left = nytimes.map(letters);
  const right = guardian.map(letters);
  let closest;
  for (const [i, a] of left.entries()) {
    for (const [j, b] of right.entries()) {
      const edits = distance(a, b);
      if (!closest || edits < closest.edits) closest = { nytimes: i, guardian: j, edits };
    }
  }
  return closest;
}
