import {block as sendBlock} from './transfer-fixture.mjs';

// Synthetic sources. Hashes, signatures and nonces produced by block_create on
// the bundled dev node; these blocks are for validation, not publication.
const account = sendBlock.account;
const base = {type: 'state', subtype: 'receive', account, representative: account};
const firstBlock = {...base, previous: '0'.repeat(64), balance: '40', link: 'AB'.repeat(32)};
const firstHash = '1350139FD4B4029BFC2142A542F02477D022B0AC615DBF6BF0486BD8A49E2EA4';
const laterBlock = {...base, previous: firstHash, balance: '9007199254741033', link: 'CD'.repeat(32)};
export const claimFixtures = [
  {block: firstBlock, amount: '40', balance: '0', root: 'F65333FA6303B6A23DEFD7DE2AF8AA461CB047CCBF12D4EDD29EF3B1EBA6706B',
    hash: firstHash, work: '875773ce26f02df6',
    signature: 'B16C5224D46BF91B01B46D7795E159FDD176A98D472D3E7A6F619B0B4567C8262D6A317EC3435BCCCC666CC048124148A0DAFAA666305583C9C30E83B8BE530E'},
  {block: laterBlock, amount: '9007199254740993', balance: '40', root: firstHash,
    hash: 'FAF468F8EECFEFE978D97FCD93E17D76BC9E8CDF01DF2E5783B1564356797E9D', work: '51df898864bb6341',
    signature: '275BCACAC64D1484A8BF314F6026EBAD8C501AE1898B0D9E3E6551F03D9843848A9BDCBA2C2B626C5E9C86668D8F332B0E88CFC096A18AA147B1F9E986B0A209'},
];
