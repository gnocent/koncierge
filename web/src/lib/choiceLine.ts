// What the line of choice draws (`frame/ChoiceLine`): a half with a single choice is not drawn, and the views keep one order.

export type Forme = 'drawing' | 'time' | 'table';

const ORDER: Forme[] = ['drawing', 'time', 'table'];

export function choiceHalves<A, V extends { forme: Forme }>(axes: A[] = [], views: V[] = []): { axes: A[]; views: V[] } {
  return {
    axes: axes.length > 1 ? axes : [],
    views: views.length > 1 ? [...views].sort((a, b) => ORDER.indexOf(a.forme) - ORDER.indexOf(b.forme)) : [],
  };
}
