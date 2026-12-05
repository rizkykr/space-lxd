import assert from 'node:assert/strict';
import {
  createUpdateProgress,
  finishUpdateProgress,
  updateProgressFromLines,
} from '../src/utils/systemUpdateProgress.js';

const t = (key, values) => values ? `${key}:${values.current}/${values.total}` : key;
const queued = createUpdateProgress(t);
assert.equal(queued.percent, 0);

const building = updateProgressFromLines(['[3/5] Fetch and build the application'], queued, t);
assert.equal(building.stage, 'header.progressBuild');
assert.equal(building.step, 'header.progressStep:3/5');
assert.equal(building.percent, 60);

const complete = finishUpdateProgress(t);
assert.equal(complete.percent, 100);

console.log('System update progress checks passed.');
