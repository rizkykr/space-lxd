const distroNames = {
  ubuntu: 'Ubuntu',
  almalinux: 'AlmaLinux',
  alpine: 'Alpine Linux',
  archlinux: 'Arch Linux',
  centos: 'CentOS',
  debian: 'Debian',
  fedora: 'Fedora',
  gentoo: 'Gentoo',
  opensuse: 'openSUSE',
  rockylinux: 'Rocky Linux',
  voidlinux: 'Void Linux',
};
const rollingDistributions = new Set(['archlinux', 'gentoo', 'voidlinux']);

export function getImageVersions(images, type, currentYear = new Date().getUTCFullYear()) {
  const groups = new Map([['ubuntu', new Map([['lts', 'ubuntu:lts']])]]);
  for (const { alias, type: imageType } of images) {
    if (imageType !== type) continue;

    const ubuntu = /^ubuntu:([0-9]{2})\.04$/.exec(alias);
    const image = /^images:([a-z][a-z0-9-]*)(?:\/([0-9]+(?:\.[0-9]+)*|current|edge|rolling|tumbleweed))?(\/cloud)?$/.exec(alias);
    let distro, version;
    if (ubuntu) {
      const year = 2000 + Number(ubuntu[1]);
      if (year % 2 !== 0 || year < currentYear - 5 || year > currentYear) continue;
      distro = 'ubuntu';
      version = `${ubuntu[1]}.04`;
    } else if (image && image[1] !== 'ubuntu') {
      distro = image[1];
      if (!image[2] && !rollingDistributions.has(distro)) continue;
      version = !image[2] || image[2] === 'current' ? 'rolling' : image[2];
    } else {
      continue;
    }
    if (!groups.has(distro)) groups.set(distro, new Map());
    const versions = groups.get(distro);
    if (!versions.has(version) || versions.get(version).endsWith('/cloud')) {
      versions.set(version, alias);
    }
  }

  return [...groups].map(([id, versions]) => ({
    id,
    name: distroNames[id] ?? id.replace(/(^|-)([a-z])/g, (_, separator, letter) => `${separator ? ' ' : ''}${letter.toUpperCase()}`),
    versions: [...versions].map(([version, alias]) => ({ version, alias })).sort((a, b) => {
      if (a.version === 'lts') return -1;
      if (b.version === 'lts') return 1;
      const aNumbered = /^\d/.test(a.version);
      const bNumbered = /^\d/.test(b.version);
      if (aNumbered !== bNumbered) return aNumbered ? -1 : 1;
      return b.version.localeCompare(a.version, undefined, { numeric: true });
    }),
  })).sort((a, b) => a.id === 'ubuntu' ? -1 : b.id === 'ubuntu' ? 1 : a.name.localeCompare(b.name));
}
