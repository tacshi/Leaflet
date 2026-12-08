-- * A page deleted for good (purged_at is not null) no longer passes its
--   shares down to any non-purged descendant (binned or live): page_ancestors
--   exposes purged_at, can_read_page refuses any page with a purged ancestor,
--   and page_role refuses non-purged descendants under a purged ancestor
--   (while keeping purged tombstones readable to collaborators who had them).
--   Restoring a page out from under a purged parent requires space ownership
--   explicitly (forbidden_restore) before pages_purge detaches parent_id.
-- * files_guard protects binned (kept = true) file metadata from tampering by
--   non-owners, while allowing pages_purged to detach and soft-delete
--   cross-space collaborator files cleanly. files_purge clamps files.deleted_at
--   to <= now() when not purged, and files_select_shared hides soft-deleted
--   file metadata from viewers invited after deletion.
-- * pages_purged records collaborator file objects even when storage_path was
--   already scrubbed, records page images in purged_objects (and extends
--   purged_objects_read/remove to bucket_id = 'images'), soft-deletes/detaches
--   cross-space collaborator files instead of hard-deleting them, and removes
--   pending page_permissions invites. accept_page_invite and shares_page_with
--   ignore deleted/purged pages.

-- ---------------------------------------------------------------------------
-- page_ancestors, page_role, can_read_page: purged ancestors stop inheritance
-- ---------------------------------------------------------------------------

drop function public.page_ancestors(uuid);
create function public.page_ancestors(p_page_id uuid)
returns table (
  id uuid,
  parent_id uuid,
  space_id uuid,
  placed_at timestamptz,
  deleted_at timestamptz,
  purged_at timestamptz,
  depth integer
)
language plpgsql
stable
set search_path = ''
as $$
declare
  v_next uuid := p_page_id;
begin
  for v_depth in 0 .. 999 loop
    select p.id, p.parent_id, p.space_id, p.placed_at, p.deleted_at, p.purged_at, v_depth
    into id, parent_id, space_id, placed_at, deleted_at, purged_at, depth
    from public.pages p
    where p.id = v_next;
    exit when not found;
    return next;
    exit when parent_id is null;
    v_next := parent_id;
  end loop;
end;
$$;

revoke execute on function public.page_ancestors(uuid) from public, anon, authenticated, service_role;

create or replace function public.page_role(p_page_id uuid)
returns text
language sql
stable
security definer
set search_path = ''
as $$
  with chain as (
    select a.id, a.purged_at, a.depth from public.page_ancestors(p_page_id) a
  ),
  self_purged as (
    select exists (select 1 from chain where depth = 0 and purged_at is not null) as yes
  )
  select case
    when (select auth.uid()) is null then null
    when exists (
      select 1 from public.pages p
      join public.spaces s on s.id = p.space_id
      where p.id = p_page_id and s.owner_id = (select auth.uid())
    ) then 'owner'
    when not (select yes from self_purged)
         and exists (select 1 from chain where depth > 0 and purged_at is not null) then null
    when exists (
      select 1 from chain c
      join public.page_permissions pp on pp.page_id = c.id
      where pp.user_id = (select auth.uid()) and pp.role = 'editor'
        and pp.accepted_at is not null
    ) then 'editor'
    when exists (
      select 1 from chain c
      join public.page_permissions pp on pp.page_id = c.id
      where pp.user_id = (select auth.uid()) and pp.role = 'viewer'
        and pp.accepted_at is not null
    ) then 'viewer'
    else null
  end;
$$;

revoke execute on function public.page_role(uuid) from public, anon, authenticated, service_role;
grant execute on function public.page_role(uuid) to authenticated;

create or replace function public.can_read_page(p_page_id uuid)
returns boolean
language sql
stable
security definer
set search_path = ''
as $$
  with chain as (
    select a.id,
           a.depth,
           a.purged_at,
           coalesce(
             max(nullif(a.placed_at, (select public.placed_at_backfilled())))
               over (order by a.depth rows between unbounded preceding and 1 preceding),
             '-infinity'::timestamptz
           ) as under_since,
           min(a.deleted_at) over (order by a.depth rows between unbounded preceding and current row) as gone_since
    from public.page_ancestors(p_page_id) a
  )
  select case
    when (select auth.uid()) is null then false
    when exists (select 1 from chain where depth = 0 and purged_at is not null) then false
    when exists (
      select 1 from public.pages p
      join public.spaces s on s.id = p.space_id
      where p.id = p_page_id and s.owner_id = (select auth.uid())
    ) then true
    when exists (select 1 from chain where purged_at is not null) then false
    else exists (
      select 1 from chain c
      join public.page_permissions pp on pp.page_id = c.id
      where pp.user_id = (select auth.uid()) and pp.accepted_at is not null
        and greatest(pp.accepted_at, c.under_since) <= coalesce(c.gone_since, 'infinity'::timestamptz)
    )
  end;
$$;

revoke execute on function public.can_read_page(uuid) from public, anon, authenticated, service_role;
grant execute on function public.can_read_page(uuid) to authenticated;

drop policy if exists pages_select on public.pages;
create policy pages_select on public.pages for select to authenticated
  using (
    public.is_space_owner(space_id)
    or public.page_role(id) is not null
    or (parent_id is not null and placed_at = now() and public.can_view_page(parent_id))
  );

-- ---------------------------------------------------------------------------
-- pages_purge, pages_purged, purged_objects policies
-- ---------------------------------------------------------------------------

create or replace function public.pages_purge()
returns trigger
language plpgsql
security definer
set search_path = ''
as $$
declare
  v_seen timestamptz := new.seen_updated_at;
begin
  new.seen_updated_at := null;
  if tg_op = 'UPDATE' and old.purged_at is not null then
    if new.purged_at is null or new.deleted_at is null then
      raise exception 'page_purged' using errcode = '42501';
    end if;
    return old;
  elsif new.purged_at is null then
    if new.deleted_at is null and new.parent_id is not null and exists (
      select 1 from public.pages p where p.id = new.parent_id and p.purged_at is not null
    ) then
      if (select auth.uid()) is not null and not public.is_space_owner(new.space_id) then
        raise exception 'forbidden_restore' using errcode = '42501';
      end if;
      new.parent_id := null;
    end if;
    return new;
  elsif (select auth.uid()) is not null and not public.is_space_owner(new.space_id) then
    raise exception 'forbidden_purge' using errcode = '42501';
  elsif tg_op = 'UPDATE' and v_seen is not null and date_trunc('milliseconds', old.updated_at) > v_seen then
    raise exception 'page_restored' using errcode = '42501';
  elsif tg_op = 'UPDATE' and v_seen is null and not public.purges_its_deletion(old.deleted_at, old.changed_at, new.deleted_at) then
    raise exception 'page_restored' using errcode = '42501';
  else
    new.purged_at := least(new.purged_at, now());
    new.deleted_at := least(coalesce(new.deleted_at, new.purged_at), new.purged_at);
  end if;
  new.title := '';
  new.icon := null;
  new.tags := '{}';
  new.default_template_id := null;
  new.public_link_until := null;
  return new;
end;
$$;

revoke execute on function public.pages_purge() from public, anon, authenticated, service_role;

drop policy if exists purged_objects_read on storage.objects;
create policy purged_objects_read on storage.objects for select to authenticated
  using (bucket_id in ('files', 'recordings', 'images') and public.may_remove_purged(bucket_id, name));

drop policy if exists purged_objects_remove on storage.objects;
create policy purged_objects_remove on storage.objects for delete to authenticated
  using (bucket_id in ('files', 'recordings', 'images') and public.may_remove_purged(bucket_id, name));

create or replace function public.pages_purged()
returns trigger
language plpgsql
security definer
set search_path = ''
as $$
declare
  v_owner uuid;
begin
  if new.purged_at is null or (tg_op = 'UPDATE' and old.purged_at is not null) then
    return null;
  end if;
  select s.owner_id into v_owner from public.spaces s where s.id = new.space_id;
  insert into public.purged_objects (bucket_id, name, owner_id, page_id)
  select 'files', f.storage_path, v_owner, new.id
  from public.files f
  where f.page_id = new.id and f.storage_path is not null
    and split_part(f.storage_path, '/', 1) = f.space_id::text
    and split_part(f.storage_path, '/', 2) = f.id::text
    and split_part(f.storage_path, '/', 3) <> ''
    and split_part(f.storage_path, '/', 4) = ''
  union
  select 'files', o.name, v_owner, new.id
  from public.files f
  join storage.objects o on o.bucket_id = 'files'
    and split_part(o.name, '/', 1) = f.space_id::text
    and split_part(o.name, '/', 2) = f.id::text
    and split_part(o.name, '/', 3) <> ''
    and split_part(o.name, '/', 4) = ''
  where f.page_id = new.id
  union
  select 'recordings', r.audio_path, v_owner, new.id
  from public.recordings r
  where r.page_id = new.id and r.audio_path is not null
    and (r.created_by is null or split_part(r.audio_path, '/', 1) = r.created_by::text)
    and split_part(split_part(r.audio_path, '/', 2), '.', 1) = r.id::text
    and split_part(r.audio_path, '/', 3) = ''
  union
  select 'images', o.name, v_owner, new.id
  from storage.objects o
  where o.bucket_id = 'images'
    and split_part(o.name, '/', 1) = new.space_id::text
    and split_part(o.name, '/', 2) = new.id::text
    and split_part(o.name, '/', 3) <> ''
    and split_part(o.name, '/', 4) = ''
  on conflict do nothing;
  delete from public.purged_objects p
  where p.owner_id = v_owner
    and not exists (select 1 from storage.objects o where o.bucket_id = p.bucket_id and o.name = p.name);
  -- A live page under it goes to the top level, out of the reach of its
  -- shares. A deleted one is in the bin, deleted for good with it or after.
  update public.pages set parent_id = null
  where parent_id = new.id and purged_at is null and deleted_at is null;
  delete from public.page_content where page_id = new.id;
  delete from public.page_history where page_id = new.id;
  delete from public.comments where page_id = new.id;
  delete from public.recordings where page_id = new.id;
  delete from public.files where page_id = new.id and space_id = new.space_id;
  update public.files
  set page_id = null,
      deleted_at = coalesce(deleted_at, new.purged_at),
      kept = false
  where page_id = new.id and space_id <> new.space_id;
  delete from public.page_permissions where page_id = new.id and accepted_at is null;
  delete from public.page_email_invites where page_id = new.id;
  return null;
end;
$$;

revoke execute on function public.pages_purged() from public, anon, authenticated, service_role;

-- ---------------------------------------------------------------------------
-- files: guard binned metadata, clamp deleted_at, hide late binned metadata
-- ---------------------------------------------------------------------------

create or replace function public.files_guard()
returns trigger
language plpgsql
security definer
set search_path = ''
as $$
declare
  v_uid uuid := auth.uid();
  v_new jsonb;
  v_old jsonb;
begin
  if tg_op = 'UPDATE' and new.space_id is distinct from old.space_id then
    raise exception 'space_immutable' using errcode = '23514';
  end if;

  if v_uid is not null then
    if tg_op = 'INSERT' then
      new.created_by := v_uid;
    else
      new.created_by := old.created_by;
    end if;
  end if;

  if new.page_id is not null
     and (tg_op = 'INSERT' or new.page_id is distinct from old.page_id)
     and not exists (
       select 1 from public.pages p where p.id = new.page_id and p.space_id = new.space_id
     )
     and v_uid is not null
     and not public.can_edit_page(new.page_id)
     and not (tg_op = 'INSERT' and exists (
       select 1 from public.files f where f.id = new.id and f.page_id = new.page_id
     )) then
    raise exception 'forbidden_file_page' using errcode = '42501';
  end if;

  if new.folder_id is not null
     and (tg_op = 'INSERT' or new.folder_id is distinct from old.folder_id)
     and not exists (
       select 1 from public.folders f where f.id = new.folder_id and f.space_id = new.space_id
     ) then
    raise exception 'folder_in_other_space' using errcode = '23514';
  end if;

  if tg_op = 'UPDATE' and v_uid is not null and not public.is_space_owner(old.space_id) then
    v_new := to_jsonb(new) - 'deleted_at' - 'updated_at' - 'changed_at';
    v_old := to_jsonb(old) - 'deleted_at' - 'updated_at' - 'changed_at';
    -- Only scrubbed deleted rows (purged or non-binned) drop metadata columns.
    if old.deleted_at is not null and (old.purged_at is not null or not coalesce(old.kept, false)) then
      v_new := v_new - 'name' - 'mime_type' - 'size_bytes' - 'storage_path';
      v_old := v_old - 'name' - 'mime_type' - 'size_bytes' - 'storage_path';
    end if;
    -- The deleted or purged page is out of sight by now: the delete or purge
    -- runs in the same transaction.
    if new.page_id is null and old.page_id is not null
       and not exists (select 1 from public.pages p where p.id = old.page_id and p.purged_at is null) then
      v_new := v_new - 'page_id' - 'kept';
      v_old := v_old - 'page_id' - 'kept';
    end if;
    if v_new is distinct from v_old
       or (new.deleted_at is distinct from old.deleted_at
           and (old.deleted_at is not null or new.deleted_at is null)) then
      raise exception 'forbidden_file_change' using errcode = '42501';
    end if;
  end if;

  return new;
end;
$$;

revoke execute on function public.files_guard() from public, anon, authenticated, service_role;

create or replace function public.files_purge()
returns trigger
language plpgsql
security definer
set search_path = ''
as $$
declare
  v_seen timestamptz := new.seen_updated_at;
begin
  new.seen_updated_at := null;
  if tg_op = 'UPDATE' and old.purged_at is not null then
    if new.purged_at is null or new.deleted_at is null then
      raise exception 'file_purged' using errcode = '42501';
    end if;
    return old;
  elsif new.purged_at is not null then
    if (select auth.uid()) is not null and not public.is_space_owner(new.space_id) then
      raise exception 'forbidden_purge' using errcode = '42501';
    end if;
    if tg_op = 'UPDATE' and v_seen is not null and date_trunc('milliseconds', old.updated_at) > v_seen
       or tg_op = 'UPDATE' and v_seen is null and not public.purges_its_deletion(old.deleted_at, old.changed_at, new.deleted_at) then
      raise exception 'file_restored' using errcode = '42501';
    end if;
    new.purged_at := least(new.purged_at, now());
    new.deleted_at := least(coalesce(new.deleted_at, new.purged_at), new.purged_at);
  elsif new.deleted_at is not null then
    new.deleted_at := least(new.deleted_at, now());
  end if;
  return new;
end;
$$;

revoke execute on function public.files_purge() from public, anon, authenticated, service_role;

drop policy if exists files_select_shared on public.files;
create policy files_select_shared on public.files for select to authenticated
  using (
    page_id is not null
    and public.can_read_page(page_id)
    and (
      deleted_at is null
      or public.page_role(page_id) = 'owner'
      or coalesce(public.page_history_since(page_id), 'infinity'::timestamptz) <= deleted_at
    )
  );

-- ---------------------------------------------------------------------------
-- accept_page_invite and shares_page_with: ignore deleted/purged pages
-- ---------------------------------------------------------------------------

create or replace function public.accept_page_invite(p_page_id uuid)
returns void
language plpgsql
security definer
set search_path = ''
as $$
declare
  v_uid uuid := auth.uid();
begin
  if v_uid is null then
    raise exception 'not_signed_in' using errcode = '42501';
  end if;
  if not exists (
    select 1 from public.pages p
    where p.id = p_page_id and p.deleted_at is null and p.purged_at is null
  ) then
    raise exception 'no_invite' using errcode = 'P0002';
  end if;
  update public.page_permissions pp
  set accepted_at = now()
  where pp.page_id = p_page_id and pp.user_id = v_uid and pp.accepted_at is null;
  if not found and not exists (
    select 1 from public.page_permissions pp
    where pp.page_id = p_page_id and pp.user_id = v_uid
  ) then
    raise exception 'no_invite' using errcode = 'P0002';
  end if;
end;
$$;

revoke execute on function public.accept_page_invite(uuid) from public, anon, authenticated, service_role;
grant execute on function public.accept_page_invite(uuid) to authenticated;

create or replace function public.shares_page_with(p_other uuid)
returns boolean
language sql
stable
security definer
set search_path = ''
as $$
  with mine as (
    select a.id
    from public.page_permissions pp
    join public.pages p on p.id = pp.page_id and p.deleted_at is null and p.purged_at is null
    cross join lateral public.page_ancestors(pp.page_id) a
    where pp.user_id = (select auth.uid()) and pp.accepted_at is not null
      and a.deleted_at is null and a.purged_at is null
  ),
  theirs as (
    select a.id
    from public.page_permissions pp
    join public.pages p on p.id = pp.page_id and p.deleted_at is null and p.purged_at is null
    cross join lateral public.page_ancestors(pp.page_id) a
    where pp.user_id = p_other and pp.accepted_at is not null
      and a.deleted_at is null and a.purged_at is null
  )
  select exists (
    select 1
    from public.page_permissions pp
    join public.pages p on p.id = pp.page_id and p.deleted_at is null and p.purged_at is null
    join public.spaces s on s.id = p.space_id
    where pp.accepted_at is not null
      and ((pp.user_id = (select auth.uid()) and s.owner_id = p_other)
        or (pp.user_id = p_other and s.owner_id = (select auth.uid())))
  ) or exists (
    select 1 from public.page_permissions b
    join public.pages p on p.id = b.page_id and p.deleted_at is null and p.purged_at is null
    where b.user_id = p_other and b.accepted_at is not null
      and b.page_id in (select m.id from mine m)
  ) or exists (
    select 1 from public.page_permissions a
    join public.pages p on p.id = a.page_id and p.deleted_at is null and p.purged_at is null
    where a.user_id = (select auth.uid()) and a.accepted_at is not null
      and a.page_id in (select t.id from theirs t)
  );
$$;

revoke execute on function public.shares_page_with(uuid) from public, anon, authenticated, service_role;
grant execute on function public.shares_page_with(uuid) to authenticated;

-- Clean up any pending page_permissions left on already-purged pages.
delete from public.page_permissions pp
where pp.accepted_at is null
  and exists (select 1 from public.pages p where p.id = pp.page_id and p.purged_at is not null);
