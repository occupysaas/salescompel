export const plan35Expected = [
  [
    "/services/data/v65.0/sobjects/RecordType/describe",
    "get",
    "candidateDescribeRecordType",
  ],
  [
    "/services/data/v65.0/sobjects/RecordType/{recordId}",
    "get",
    "candidateReadRecordType",
  ],
  // Plan 58 (the main inventory file is at the line limit).
  [
    "/services/data/v65.0/sobjects/{object}/listviews/recent",
    "get",
    "recentListViews",
  ],
];
