import type { LibraryKind } from "./api";

/** The kinds of library, with a default name, an example folder and file naming. */
/** Kinds kept off Home's Spotlight and Recently added unless the library
 *  says otherwise (the server's catalog.PrivateKind). */
export function offHomeByDefault(kind: LibraryKind): boolean {
  return kind === "personal" || kind === "adult_clip" || kind === "adult_movie" || kind === "picture";
}

export const KINDS: { type: LibraryKind; label: string; name: string; folder: string; naming: string; note?: string }[] = [
  { type: "movie", label: "Movies", name: "Movies", folder: "/media/movies", naming: "Alien (1979).mkv" },
  { type: "tv", label: "TV shows", name: "TV Shows", folder: "/media/tv", naming: "3 Body Problem/Season 1/3 Body Problem - S01E01.mkv" },
  { type: "music", label: "Music", name: "Music", folder: "/media/music", naming: "3 Doors Down/Away From the Sun (2002)/01 - When I'm Gone.flac" },
  { type: "audiobook", label: "Audiobooks", name: "Audiobooks", folder: "/media/audiobooks", naming: "Author/Series/Book Title.m4b" },
  { type: "book", label: "Ebooks", name: "Ebooks", folder: "/media/ebooks", naming: "Author/Author - [Series 01] - Title.epub" },
  { type: "comic", label: "Comics", name: "Comics", folder: "/media/comics", naming: "Aliens - Book One/Aliens - Book One - 1.cbr" },
  { type: "musicvideo", label: "Music videos", name: "Music Videos", folder: "/media/musicvideos", naming: "Alice In Chains - No Excuses (MTV Unplugged).mp4" },
  {
    type: "picture",
    label: "Pictures",
    name: "Pictures",
    folder: "/media/pictures",
    naming: "Trips/2024 Lisbon/IMG_2041.HEIC",
    note: "Photos and other pictures, read from the files alone and never looked up online: sorted by when and where they were taken, their type or folder. Kept off Home's shared rows and out of the CineVault Cache.",
  },
  {
    type: "personal",
    label: "Personal videos",
    name: "Personal Videos",
    folder: "/media/personal",
    naming: "Birthdays/Mia's 5th Birthday (2024).mp4",
    note: "Home videos and your own recordings: named from their files, never looked up online, and kept off Home's spotlight and Recently added.",
  },
  {
    type: "adult_clip",
    label: "Adult clips",
    name: "Adult Clips",
    folder: "/media/adult/clips",
    naming: "Studio/Clip name.mp4",
    note: "Never looked up online. Always 18+: hidden from children, and from everyone else until you give them access (Settings → Users → Access…). Kept out of Home's shared rows and the CineVault Cache.",
  },
  {
    type: "adult_movie",
    label: "Adult movies",
    name: "Adult Movies",
    folder: "/media/adult/movies",
    naming: "Debbie Does Dallas (1978).mkv",
    note: "Released adult films, looked up on TMDb with its adult titles. Always 18+: hidden from children, and from everyone else until you give them access (Settings → Users → Access…). Kept out of Home's shared rows, TMDb collections and the CineVault Cache.",
  },
];
