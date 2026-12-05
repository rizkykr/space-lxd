const steps = {
  1: ['header.progressPreparing', 'header.progressPrepareDetail', 20],
  2: ['header.progressCheckLXD', 'header.progressCheckLXDDetail', 40],
  3: ['header.progressBuild', 'header.progressBuildDetail', 60],
  4: ['header.progressInstall', 'header.progressInstallDetail', 80],
  5: ['header.progressRestart', 'header.progressRestartDetail', 92],
};

export function createUpdateProgress(t) {
  return {
    stage: t('header.progressQueued'),
    detail: t('header.progressQueuedDetail'),
    step: '',
    percent: 0,
  };
}

export function updateProgressFromLines(lines, current, t) {
  let next = current;

  for (const line of lines) {
    const normalized = line.toLowerCase();
    const step = line.match(/\[(\d+)\/5\]/);
    if (step && steps[step[1]]) {
      const [stage, detail, percent] = steps[step[1]];
      next = {
        stage: t(stage),
        detail: t(detail),
        step: t('header.progressStep', { current: step[1], total: 5 }),
        percent: Math.max(next.percent, percent),
      };
    } else if (normalized.includes('fetching the latest release branch') || normalized.includes('mengunduh update terbaru')) {
      next = {
        stage: t('header.progressFetching'),
        detail: t('header.progressFetchingDetail'),
        step: '',
        percent: Math.max(next.percent, 10),
      };
    } else if (normalized.includes('source code berhasil diperbarui')) {
      next = {
        stage: t('header.progressBuild'),
        detail: t('header.progressBuildDetail'),
        step: '',
        percent: Math.max(next.percent, 45),
      };
    } else if (normalized.includes('kompilasi') || normalized.includes('building the ui') || normalized.includes('go build')) {
      next = {
        stage: t('header.progressBuild'),
        detail: t('header.progressBuildDetail'),
        step: '',
        percent: Math.max(next.percent, normalized.includes('berhasil') ? 78 : 60),
      };
    } else if (normalized.includes('refresh daemon service') || normalized.includes('update selesai')) {
      next = {
        stage: t('header.progressVerify'),
        detail: t('header.progressVerifyDetail'),
        step: '',
        percent: Math.max(next.percent, 92),
      };
    }
  }

  return next;
}

export function finishUpdateProgress(t) {
  return {
    stage: t('header.progressComplete'),
    detail: t('header.progressCompleteDetail'),
    step: '',
    percent: 100,
  };
}

export function failUpdateProgress(error, current, t) {
  return {
    ...current,
    stage: t('header.progressFailed'),
    detail: error,
    step: '',
  };
}
