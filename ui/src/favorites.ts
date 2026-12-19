import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./api";
import type { Favorites } from "./gen/server";

// useFavorites is the favorite repositories, and how to change them. Each
// change answers with the favorites as they are now, which the page takes
// at once; the home cards are read again.
export function useFavorites() {
  const queries = useQueryClient();
  const favorites = useQuery({ queryKey: ["favorites"], queryFn: api.favorites });
  const done = (f: Favorites) => {
    queries.setQueryData(["favorites"], f);
    void queries.invalidateQueries({ queryKey: ["home"] });
    void queries.invalidateQueries({ queryKey: ["repos"] });
  };
  const add = useMutation({ mutationFn: api.addFavorite, onSuccess: done });
  const remove = useMutation({ mutationFn: api.removeFavorite, onSuccess: done });
  const order = useMutation({ mutationFn: api.orderFavorites, onSuccess: done });
  const list = favorites.data?.favorites ?? [];
  const has = (repo: string) => list.some((f) => f.toLowerCase() === repo.toLowerCase());
  const error = add.error ?? remove.error ?? order.error;
  return {
    list,
    loaded: favorites.isSuccess,
    has,
    toggle: (repo: string) => (has(repo) ? remove.mutate(repo) : add.mutate(repo)),
    add: (repo: string) => add.mutate(repo),
    remove: (repo: string) => remove.mutate(repo),
    order: (o: string[]) => order.mutate(o),
    busy: add.isPending || remove.isPending || order.isPending,
    error: error ? error.message : null,
  };
}
